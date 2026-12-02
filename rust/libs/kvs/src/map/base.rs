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

use futures::{Stream, StreamExt};
use redb::{Database, ReadableDatabase, ReadableTable, TableDefinition};
use serde::{Serialize, de::DeserializeOwned};
use std::borrow::Borrow;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use tokio::sync::mpsc;
use tokio_stream::wrappers::ReceiverStream;
use tracing::instrument;
use wincode::{SchemaRead, SchemaWrite, config::DefaultConfig};

use crate::map::{
    codec::Codec,
    error::Error,
    types::{KeyType, ValueType},
};

/// A trait that defines the core functionality of a key-value map.
pub trait MapBase: Sized + Sync + Send + 'static {
    /// The key type for the map.
    type K: KeyType;
    /// The value type for the map.
    type V: ValueType;
    /// The codec used for serializing and deserializing keys and values.
    type C: Codec;

    /// Creates a new map instance.
    fn new(db: Database, scan_on_startup: bool, codec: Self::C) -> Result<Self, Error>;

    /// Returns a reference to the underlying `redb` database instance.
    fn _db(&self) -> &Arc<Database>;

    /// Returns the primary `redb` table definition for iteration and reads.
    fn _table(&self) -> TableDefinition<'static, &'static [u8], &'static [u8]>;

    /// Returns a reference to the atomic counter for the map's length.
    fn _len(&self) -> &AtomicUsize;

    /// Returns a reference to the codec used by the map.
    fn _codec(&self) -> &Arc<Self::C>;

    /// Retrieves the value and timestamp associated with a given key.
    fn get<Q>(&self, key: &Q) -> impl Future<Output = Result<(Self::V, u128), Error>> + Send
    where
        Self::K: Borrow<Q>,
        Q: Serialize + SchemaWrite<DefaultConfig, Src = Q> + ?Sized + Sync;

    /// Inserts or updates a key-value pair with a specified timestamp.
    fn set(
        &self,
        key: Self::K,
        value: Self::V,
        timestamp: u128,
    ) -> impl Future<Output = Result<(), Error>> + Send;

    /// Deletes a pair by its key and returns the associated value.
    fn delete<Q>(&self, key: &Q) -> impl Future<Output = Result<Self::V, Error>> + Send
    where
        Self::K: Borrow<Q>,
        Q: Serialize + SchemaWrite<DefaultConfig, Src = Q> + ?Sized + Sync;

    /// Iterates over all key-value pairs using a callback function.
    #[instrument(skip(self, f))]
    fn range<F>(&self, mut f: F) -> impl Future<Output = Result<(), Error>> + Send
    where
        F: FnMut(&Self::K, &Self::V, u128) -> Result<bool, Error> + Send + 'static,
    {
        let mut stream = Box::pin(self.range_stream());
        async move {
            while let Some(item) = stream.next().await {
                let (k, v, ts) = item?;
                if !f(&k, &v, ts)? {
                    break;
                }
            }
            Ok(())
        }
    }

    /// Returns a stream over all key-value pairs in the map.
    #[instrument(skip(self))]
    fn range_stream(&self) -> impl Stream<Item = Result<(Self::K, Self::V, u128), Error>> + Send {
        let codec = self._codec().clone();
        let db = self._db().clone();
        let table_def = self._table();
        let (tx, rx) = mpsc::channel(128);

        tokio::task::spawn_blocking(move || {
            let read_txn = match db.begin_read() {
                Ok(txn) => txn,
                Err(e) => {
                    let _ = tx.blocking_send(Err(Error::from(e)));
                    return;
                }
            };
            let table = match read_txn.open_table(table_def) {
                Ok(t) => t,
                Err(e) => {
                    let _ = tx.blocking_send(Err(Error::from(e)));
                    return;
                }
            };
            let iter = match table.iter() {
                Ok(it) => it,
                Err(e) => {
                    let _ = tx.blocking_send(Err(Error::from(e)));
                    return;
                }
            };
            for item in iter {
                let result = (|| {
                    let (k_guard, payload_guard) = item?;
                    let (v_b, ts): (Vec<u8>, u128) = wincode::deserialize(payload_guard.value())
                        .map_err(|e| Error::Codec {
                            source: Box::new(e),
                        })?;
                    let k: Self::K = codec.decode(k_guard.value())?;
                    let v: Self::V = codec.decode(&v_b)?;
                    Ok((k, v, ts))
                })();

                if tx.blocking_send(result).is_err() {
                    break;
                }
            }
        });

        ReceiverStream::new(rx)
    }

    /// Returns the number of elements in the map.
    #[instrument(skip(self))]
    fn len(&self) -> usize {
        self._len().load(Ordering::Relaxed)
    }

    /// Returns true if the map contains no elements.
    #[instrument(skip(self))]
    fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// Ensures pending committed state is visible on disk (commits in `redb` are already durable).
    #[instrument(skip(self))]
    fn flush(&self) -> impl Future<Output = Result<(), Error>> + Send {
        let db = self._db().clone();
        async {
            tokio::task::spawn_blocking(move || -> Result<(), Error> {
                let _ = db.begin_read()?;
                Ok(())
            })
            .await?
        }
    }

    // --- Private Helper Methods ---

    /// Internal helper to get a value from db given a key.
    fn perform_get<Input, Output>(
        &self,
        key: &Input,
        table_def: TableDefinition<'static, &'static [u8], &'static [u8]>,
    ) -> impl Future<Output = Result<(Output, u128), Error>> + Send
    where
        Input: Serialize + SchemaWrite<DefaultConfig, Src = Input> + ?Sized + Sync,
        Output: DeserializeOwned
            + for<'de> SchemaRead<'de, DefaultConfig, Dst = Output>
            + Send
            + 'static,
    {
        let db = self._db().clone();
        let codec = self._codec().clone();

        async move {
            let encoded_input = codec.encode(key)?;
            tokio::task::spawn_blocking(move || -> Result<(Output, u128), Error> {
                let read_txn = db.begin_read()?;
                let table = read_txn.open_table(table_def)?;
                let payload_guard = table
                    .get(encoded_input.as_slice())?
                    .ok_or(Error::NotFound)?;

                let (output_bytes, ts): (Vec<u8>, u128) =
                    wincode::deserialize(payload_guard.value()).map_err(|e| Error::Codec {
                        source: Box::new(e),
                    })?;
                let output = codec.decode(&output_bytes)?;
                Ok((output, ts))
            })
            .await?
        }
    }

    /// Internal helper to set an entry to db.
    fn perform_set<F>(
        &self,
        key: Self::K,
        value: Self::V,
        timestamp: u128,
        f: F,
    ) -> impl Future<Output = Result<(), Error>> + Send
    where
        F: FnOnce(Arc<Database>, Vec<u8>, Vec<u8>, u128) -> Result<bool, Error> + Send + 'static,
    {
        let db = self._db().clone();
        let codec = self._codec().clone();

        async move {
            let key_bytes = codec.encode(&key)?;
            let val_bytes = codec.encode(&value)?;
            let was_inserted = tokio::task::spawn_blocking(move || -> Result<bool, Error> {
                f(db, key_bytes, val_bytes, timestamp)
            })
            .await??;

            if was_inserted {
                self._len().fetch_add(1, Ordering::SeqCst);
            }

            Ok(())
        }
    }

    /// Internal helper to delete an entry from db.
    fn perform_delete<Input, Output, F>(
        &self,
        key: &Input,
        f: F,
    ) -> impl Future<Output = Result<Output, Error>> + Send
    where
        Input: Serialize + SchemaWrite<DefaultConfig, Src = Input> + ?Sized + Sync,
        Output: DeserializeOwned
            + for<'de> SchemaRead<'de, DefaultConfig, Dst = Output>
            + Send
            + 'static,
        F: FnOnce(Arc<Database>, Vec<u8>) -> Result<Option<Vec<u8>>, Error> + Send + 'static,
    {
        let db = self._db().clone();
        let codec = self._codec().clone();

        async move {
            let encoded_input = codec.encode(key)?;
            let deleted_bytes = tokio::task::spawn_blocking(move || f(db, encoded_input)).await??;

            if let Some(bytes_to_decode) = deleted_bytes {
                self._len().fetch_sub(1, Ordering::SeqCst);
                codec.decode(&bytes_to_decode)
            } else {
                Err(Error::NotFound)
            }
        }
    }
}
