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

use thiserror::Error;

/// Custom error type for all operations within `kvs`.
#[derive(Error, Debug)]
pub enum Error {
    #[error("item not found")]
    NotFound,
    /// Errors from the underlying `redb` database engine.
    #[error("redb error: {source}")]
    Storage {
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    /// I/O errors.
    #[error("I/O error")]
    Io(#[from] std::io::Error),
    /// Error during serialization or deserialization.
    #[error("codec error")]
    Codec {
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    /// Error related to internal Tokio task management, typically from `spawn_blocking`.
    #[error("internal task error")]
    Internal(#[from] tokio::task::JoinError),
}

impl From<redb::DatabaseError> for Error {
    fn from(err: redb::DatabaseError) -> Self {
        Self::Storage {
            source: Box::new(err),
        }
    }
}

impl From<redb::StorageError> for Error {
    fn from(err: redb::StorageError) -> Self {
        Self::Storage {
            source: Box::new(err),
        }
    }
}

impl From<redb::TableError> for Error {
    fn from(err: redb::TableError) -> Self {
        Self::Storage {
            source: Box::new(err),
        }
    }
}

impl From<redb::TransactionError> for Error {
    fn from(err: redb::TransactionError) -> Self {
        Self::Storage {
            source: Box::new(err),
        }
    }
}

impl From<redb::CommitError> for Error {
    fn from(err: redb::CommitError) -> Self {
        Self::Storage {
            source: Box::new(err),
        }
    }
}
