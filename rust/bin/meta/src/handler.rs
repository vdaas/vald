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
mod meta;

use anyhow::Result;
use redb::{Database, TableDefinition};
use std::path::{Path, PathBuf};
use std::sync::Arc;

pub(crate) const META_TABLE: TableDefinition<'static, &'static [u8], &'static [u8]> =
    TableDefinition::new("meta_bucket");

pub struct Meta {
    db: Arc<Database>,
}

fn resolve_db_path(cfg_path: &str) -> std::io::Result<PathBuf> {
    let p = Path::new(cfg_path);
    if !p.is_dir()
        && !cfg_path.ends_with('/')
        && p.extension().and_then(|e| e.to_str()) == Some("redb")
    {
        if let Some(parent) = p.parent()
            && !parent.as_os_str().is_empty()
        {
            std::fs::create_dir_all(parent)?;
        }
        Ok(p.to_path_buf())
    } else {
        let db_file = p.join("meta.redb");
        if !db_file.exists() && p.join("conf").exists() && p.join("db").exists() {
            return Err(std::io::Error::new(
                std::io::ErrorKind::InvalidData,
                format!(
                    "legacy sled database detected in '{}'; migrate or remove existing sled files before initializing redb storage",
                    p.display()
                ),
            ));
        }
        std::fs::create_dir_all(p)?;
        Ok(db_file)
    }
}

impl Meta {
    pub fn new(cfg_path: &str) -> Result<Self> {
        let db_path = resolve_db_path(cfg_path)?;
        let db = Database::create(db_path)?;
        let write_txn = db.begin_write()?;
        {
            let _ = write_txn.open_table(META_TABLE)?;
        }
        write_txn.commit()?;

        Ok(Meta { db: Arc::new(db) })
    }
}
