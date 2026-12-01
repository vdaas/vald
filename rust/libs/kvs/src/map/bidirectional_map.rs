// Copyright (C) 2019-2026 vdaas.org vald team <vald@vdaas.org>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// You may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

use redb::{Database, ReadableTable, ReadableTableMetadata, TableDefinition};
use serde::Serialize;
use std::{
    borrow::Borrow,
    sync::{Arc, atomic::AtomicUsize},
};
use tracing::instrument;
use wincode::{SchemaWrite, config::DefaultConfig};

use crate::map::{
    base::MapBase,
    codec::Codec,
    error::Error,
    types::{KeyType, ValueType},
};

const PRIMARY_TABLE: TableDefinition<'static, &'static [u8], &'static [u8]> =
    TableDefinition::new("uo");
const SECONDARY_TABLE: TableDefinition<'static, &'static [u8], &'static [u8]> =
    TableDefinition::new("ou");

/// A map implementation that allows efficient lookups of both keys and values.
pub struct BidirectionalMap<K: KeyType, V: ValueType, C: Codec> {
    db: Arc<Database>,
    len: AtomicUsize,
    codec: Arc<C>,
    _marker: std::marker::PhantomData<(K, V)>,
}

impl<K: KeyType, V: ValueType, C: Codec> MapBase for BidirectionalMap<K, V, C> {
    type K = K;
    type V = V;
    type C = C;

    fn _db(&self) -> &Arc<Database> {
        &self.db
    }

    fn _table(&self) -> TableDefinition<'static, &'static [u8], &'static [u8]> {
        PRIMARY_TABLE
    }

    fn _len(&self) -> &AtomicUsize {
        &self.len
    }

    fn _codec(&self) -> &Arc<C> {
        &self.codec
    }

    #[instrument(skip(self, key))]
    fn get<Q>(&self, key: &Q) -> impl Future<Output = Result<(Self::V, u128), Error>> + Send
    where
        Self::K: Borrow<Q>,
        Q: Serialize + SchemaWrite<DefaultConfig, Src = Q> + ?Sized + Sync,
    {
        self.perform_get(key, PRIMARY_TABLE)
    }

    #[instrument(skip(self, key, value, timestamp))]
    fn set(
        &self,
        key: Self::K,
        value: Self::V,
        timestamp: u128,
    ) -> impl Future<Output = Result<(), Error>> + Send {
        self.perform_set(key, value, timestamp, set_transaction_func)
    }

    #[instrument(skip(self, key))]
    fn delete<Q>(&self, key: &Q) -> impl Future<Output = Result<Self::V, Error>> + Send
    where
        Self::K: Borrow<Q>,
        Q: Serialize + SchemaWrite<DefaultConfig, Src = Q> + ?Sized + Sync,
    {
        self.perform_delete(key, |db, encoded_key| {
            delete_transaction_func(db, encoded_key, PRIMARY_TABLE, SECONDARY_TABLE)
        })
    }

    fn new(
        db: Database,
        scan_on_startup: bool,
        codec: C,
    ) -> Result<BidirectionalMap<K, V, C>, Error> {
        let write_txn = db.begin_write()?;
        let initial_len = {
            let pt = write_txn.open_table(PRIMARY_TABLE)?;
            let _ = write_txn.open_table(SECONDARY_TABLE)?;
            if scan_on_startup {
                pt.len()? as usize
            } else {
                0
            }
        };
        write_txn.commit()?;

        Ok(BidirectionalMap {
            db: Arc::new(db),
            len: AtomicUsize::new(initial_len),
            codec: Arc::new(codec),
            _marker: std::marker::PhantomData,
        })
    }
}

impl<K: KeyType, V: ValueType, C: Codec> BidirectionalMap<K, V, C> {
    /// Retrieves the key and timestamp associated with a given value.
    #[instrument(skip(self, value))]
    pub fn get_inverse<Q>(&self, value: &Q) -> impl Future<Output = Result<(K, u128), Error>> + Send
    where
        V: Borrow<Q>,
        Q: Serialize + SchemaWrite<DefaultConfig, Src = Q> + ?Sized + Sync,
    {
        self.perform_get(value, SECONDARY_TABLE)
    }

    /// Deletes a pair by its value and returns the associated key.
    #[instrument(skip(self, value))]
    pub fn delete_inverse<Q>(&self, value: &Q) -> impl Future<Output = Result<K, Error>> + Send
    where
        V: Borrow<Q>,
        Q: Serialize + wincode::SchemaWrite<DefaultConfig, Src = Q> + ?Sized + Sync,
    {
        self.perform_delete(value, |db, encoded_value| {
            delete_transaction_func(db, encoded_value, SECONDARY_TABLE, PRIMARY_TABLE)
        })
    }
}

// --- Private Helper Methods ---

fn set_transaction_func(
    db: Arc<Database>,
    key: Vec<u8>,
    value: Vec<u8>,
    timestamp: u128,
) -> Result<bool, Error> {
    let encoded_key_payload =
        wincode::serialize(&(key.clone(), timestamp)).map_err(|e| Error::Codec {
            source: Box::new(e),
        })?;
    let encoded_val_payload =
        wincode::serialize(&(value.clone(), timestamp)).map_err(|e| Error::Codec {
            source: Box::new(e),
        })?;

    let write_txn = db.begin_write()?;
    let is_new = {
        let mut tx1 = write_txn.open_table(PRIMARY_TABLE)?;
        let mut tx2 = write_txn.open_table(SECONDARY_TABLE)?;

        let old_val_bytes = if let Some(guard) = tx1.get(key.as_slice())? {
            let (old_val, _): (Vec<u8>, u128) =
                wincode::deserialize(guard.value()).map_err(|e| Error::Codec {
                    source: Box::new(e),
                })?;
            Some(old_val)
        } else {
            None
        };
        let is_new = old_val_bytes.is_none();
        if let Some(old_val) = old_val_bytes {
            tx2.remove(old_val.as_slice())?;
        }

        tx1.insert(key.as_slice(), encoded_val_payload.as_slice())?;
        tx2.insert(value.as_slice(), encoded_key_payload.as_slice())?;
        is_new
    };
    write_txn.commit()?;
    Ok(is_new)
}

fn delete_transaction_func(
    db: Arc<Database>,
    key: Vec<u8>,
    t1_def: TableDefinition<'static, &'static [u8], &'static [u8]>,
    t2_def: TableDefinition<'static, &'static [u8], &'static [u8]>,
) -> Result<Option<Vec<u8>>, Error> {
    let write_txn = db.begin_write()?;
    let deleted = {
        let mut tx1 = write_txn.open_table(t1_def)?;
        let mut tx2 = write_txn.open_table(t2_def)?;
        let inverse_key = if let Some(guard) = tx1.remove(key.as_slice())? {
            let (inverse_key_bytes, _): (Vec<u8>, u128) = wincode::deserialize(guard.value())
                .map_err(|e| Error::Codec {
                    source: Box::new(e),
                })?;
            Some(inverse_key_bytes)
        } else {
            None
        };
        if let Some(ref inv) = inverse_key {
            tx2.remove(inv.as_slice())?;
        }
        inverse_key
    };
    write_txn.commit()?;
    Ok(deleted)
}
