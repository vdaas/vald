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
use std::sync::atomic::AtomicUsize;
use std::{borrow::Borrow, sync::Arc};
use tracing::instrument;
use wincode::{SchemaWrite, config::DefaultConfig};

use crate::map::{
    base::MapBase,
    codec::Codec,
    error::Error,
    types::{KeyType, ValueType},
};

const TABLE: TableDefinition<'static, &'static [u8], &'static [u8]> = TableDefinition::new("tree");

/// A map implementation that stores key-value pairs in a single `redb` table.
pub struct UnidirectionalMap<K: KeyType, V: ValueType, C: Codec> {
    db: Arc<Database>,
    len: AtomicUsize,
    codec: Arc<C>,
    _marker: std::marker::PhantomData<(K, V)>,
}

impl<K: KeyType, V: ValueType, C: Codec> MapBase for UnidirectionalMap<K, V, C> {
    type K = K;
    type V = V;
    type C = C;

    fn _db(&self) -> &Arc<Database> {
        &self.db
    }

    fn _table(&self) -> TableDefinition<'static, &'static [u8], &'static [u8]> {
        TABLE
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
        self.perform_get(key, TABLE)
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
        self.perform_delete(key, delete_transaction_func)
    }

    fn new(
        db: Database,
        scan_on_startup: bool,
        codec: C,
    ) -> Result<UnidirectionalMap<K, V, C>, Error> {
        let write_txn = db.begin_write()?;
        let initial_len = {
            let table = write_txn.open_table(TABLE)?;
            if scan_on_startup {
                table.len()? as usize
            } else {
                0
            }
        };
        write_txn.commit()?;

        Ok(UnidirectionalMap {
            db: Arc::new(db),
            len: AtomicUsize::new(initial_len),
            codec: Arc::new(codec),
            _marker: std::marker::PhantomData,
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
    let encoded_payload = wincode::serialize(&(value, timestamp)).map_err(|e| Error::Codec {
        source: Box::new(e),
    })?;
    let write_txn = db.begin_write()?;
    let is_new = {
        let mut table = write_txn.open_table(TABLE)?;
        let is_new = table.get(key.as_slice())?.is_none();
        table.insert(key.as_slice(), encoded_payload.as_slice())?;
        is_new
    };
    write_txn.commit()?;
    Ok(is_new)
}

fn delete_transaction_func(db: Arc<Database>, key: Vec<u8>) -> Result<Option<Vec<u8>>, Error> {
    let write_txn = db.begin_write()?;
    let deleted = {
        let mut table = write_txn.open_table(TABLE)?;
        if let Some(payload_guard) = table.remove(key.as_slice())? {
            let (val_bytes, _): (Vec<u8>, u128) = wincode::deserialize(payload_guard.value())
                .map_err(|e| Error::Codec {
                    source: Box::new(e),
                })?;
            Some(val_bytes)
        } else {
            None
        }
    };
    write_txn.commit()?;
    Ok(deleted)
}
