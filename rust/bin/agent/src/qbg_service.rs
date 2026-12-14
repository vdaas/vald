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

use algorithm::{ANN, Error};
use anyhow::{Context, Result, anyhow, bail, ensure};
use config::Config;
use proto::payload::v1::{object::Distance, search};
use qbg::{index::Index, property::Property};
use serde::{Deserialize, Serialize};
use std::{
    collections::{BTreeMap, HashMap},
    fs::{self, File},
    path::{Path, PathBuf},
    sync::Mutex,
    time::{SystemTime, UNIX_EPOCH},
};
use tempfile::{Builder, NamedTempFile, TempDir};

const MANIFEST: &str = "current.json";
const MIN_TRAINING_VECTORS: usize = 100;
const QBG_L2: i32 = 1;
const GENERATION_PREFIX: &str = "qbg-gen-";

#[derive(Clone, Deserialize, Serialize)]
struct Record {
    oid: u32,
    timestamp: i64,
}

#[derive(Deserialize, Serialize)]
struct Manifest {
    version: u32,
    generation: String,
    dimension: usize,
    trained: bool,
    objects: BTreeMap<String, Record>,
}

struct Generation {
    index: Mutex<Index>,
    manifest: Manifest,
    ids: HashMap<u32, String>,
    // Drop the native handle before the directory. Saved generations have no TempDir owner.
    staging: Option<TempDir>,
}

impl Generation {
    fn new(index: Index, manifest: Manifest, staging: Option<TempDir>) -> Result<Self> {
        ensure!(manifest.version == 1, "unsupported QBG manifest version");
        ensure!(
            index.get_dimension()? == manifest.dimension,
            "QBG index dimension disagrees with its manifest"
        );
        let mut ids = HashMap::with_capacity(manifest.objects.len());
        for (uuid, record) in &manifest.objects {
            ensure!(
                !uuid.is_empty()
                    && record.oid > 0
                    && ids.insert(record.oid, uuid.clone()).is_none(),
                "invalid UUID or duplicate object ID in QBG manifest"
            );
        }
        Ok(Self {
            index: Mutex::new(index),
            manifest,
            ids,
            staging,
        })
    }
}

enum Mutation {
    Put { vector: Vec<f32>, timestamp: i64 },
    Delete { timestamp: i64 },
}

pub(super) struct Service {
    root: PathBuf,
    dimension: usize,
    min_training_vectors: usize,
    property: Property,
    active: Option<Generation>,
    pending: BTreeMap<String, Mutation>,
    saved: Option<String>,
    _lock: File,
}

impl Service {
    pub(super) fn open(settings: &Config) -> Result<Self> {
        let dimension: usize = settings.get("qbg.dimension").context("qbg.dimension")?;
        ensure!(
            (2..=i32::MAX as usize).contains(&dimension),
            "qbg.dimension must fit a QBG dimension and be at least 2"
        );
        let subvec: usize = option(settings, "qbg.number_of_subvectors", 1)?;
        let extended: usize = option(settings, "qbg.extended_dimension", 0)?;
        let padded = if extended == 0 { dimension } else { extended };
        ensure!(
            padded >= dimension
                && padded <= i32::MAX as usize
                && subvec > 0
                && padded % subvec == 0,
            "QBG extended dimension must cover the input and be divisible by the number of subvectors"
        );
        let distance_type: i32 = option(settings, "qbg.distance_type", QBG_L2)?;
        ensure!(
            distance_type == QBG_L2,
            "this QBG agent supports L2 distance only"
        );
        let min_training_vectors =
            option(settings, "qbg.min_training_vectors", MIN_TRAINING_VECTORS)?;
        ensure!(
            min_training_vectors >= MIN_TRAINING_VECTORS,
            "qbg.min_training_vectors must be at least {MIN_TRAINING_VECTORS}"
        );
        let root = PathBuf::from(option(settings, "qbg.index_path", "index".to_owned())?);
        fs::create_dir_all(&root)?;
        let lock = File::options()
            .write(true)
            .create(true)
            .truncate(false)
            .open(root.join(".lock"))?;
        lock.try_lock()
            .context("QBG index directory is already in use")?;

        let active = match File::open(root.join(MANIFEST)) {
            Ok(file) => {
                let manifest: Manifest =
                    serde_json::from_reader(file).context("read QBG manifest")?;
                ensure!(
                    manifest.dimension == dimension,
                    "qbg.dimension disagrees with the saved index"
                );
                let path = root
                    .join(valid_generation(&manifest.generation)?)
                    .join("index");
                let index = Index::new_prebuilt(&native_path(&path)?, manifest.trained)
                    .context("open saved QBG generation")?;
                Some(Generation::new(index, manifest, None)?)
            }
            Err(err) if err.kind() == std::io::ErrorKind::NotFound => {
                // Do not silently treat an existing native index without a UUID manifest as empty.
                for entry in fs::read_dir(&root)? {
                    let name = entry?.file_name();
                    ensure!(
                        name == ".lock"
                            || name.to_str().is_some_and(|name| {
                                valid_generation(name).is_ok() || name.starts_with(".manifest-")
                            }),
                        "QBG index directory is not empty and has no supported manifest"
                    );
                }
                None
            }
            Err(err) => return Err(err).context("open QBG manifest"),
        };

        let mut property = Property::new();
        property.set_qbg_construction_parameters(
            extended,
            dimension,
            subvec,
            option(settings, "qbg.number_of_blobs", 0)?,
            option(settings, "qbg.internal_data_type", 1)?,
            option(settings, "qbg.data_type", 1)?,
            distance_type,
        );
        property.set_qbg_build_parameters(
            option(settings, "qbg.hierarchical_clustering_init_mode", 2)?,
            option(settings, "qbg.number_of_first_objects", 0)?,
            option(settings, "qbg.number_of_first_clusters", 0)?,
            option(settings, "qbg.number_of_second_objects", 0)?,
            option(settings, "qbg.number_of_second_clusters", 0)?,
            option(settings, "qbg.number_of_third_clusters", 0)?,
            option(settings, "qbg.number_of_objects", 1000)?,
            subvec,
            option(settings, "qbg.optimization_clustering_init_mode", 2)?,
            option(settings, "qbg.rotation_iteration", 2000)?,
            option(settings, "qbg.subvector_iteration", 400)?,
            option(settings, "qbg.number_of_matrices", 3)?,
            option(settings, "qbg.rotation", true)?,
            option(settings, "qbg.repositioning", false)?,
        );
        let saved = active.as_ref().map(|g| g.manifest.generation.clone());
        Ok(Self {
            root,
            dimension,
            min_training_vectors,
            property,
            active,
            pending: BTreeMap::new(),
            saved,
            _lock: lock,
        })
    }

    fn generation_path(&self, name: &str) -> PathBuf {
        self.root.join(name).join("index")
    }

    fn active_record(&self, uuid: &str) -> Option<&Record> {
        self.active.as_ref()?.manifest.objects.get(uuid)
    }

    fn current_timestamp(&self, uuid: &str) -> Option<i64> {
        match self.pending.get(uuid) {
            Some(Mutation::Put { timestamp, .. } | Mutation::Delete { timestamp }) => {
                Some(*timestamp)
            }
            None => self.active_record(uuid).map(|record| record.timestamp),
        }
    }

    fn visible(&self, uuid: &str) -> bool {
        match self.pending.get(uuid) {
            Some(Mutation::Put { .. }) => true,
            Some(Mutation::Delete { .. }) => false,
            None => self.active_record(uuid).is_some(),
        }
    }

    fn validate_vector(&self, vector: &[f32]) -> Result<(), Error> {
        if vector.len() != self.dimension {
            return Err(Error::IncompatibleDimensionSize {
                got: vector.len(),
                want: self.dimension,
            });
        }
        if vector.iter().any(|v| !v.is_finite()) {
            return Err(Error::InvalidVector {});
        }
        Ok(())
    }

    fn build(&mut self) -> Result<()> {
        let staging = Builder::new()
            .prefix(GENERATION_PREFIX)
            .tempdir_in(&self.root)?;
        let generation = staging
            .path()
            .file_name()
            .and_then(|name| name.to_str())
            .context("temporary QBG generation is not UTF-8")?
            .to_owned();
        let path = staging.path().join("index");
        let index_path = native_path(&path)?;
        let (mut candidate, mut objects, trained) = match &self.active {
            Some(active) if active.manifest.trained => {
                copy_index(&self.generation_path(&active.manifest.generation), &path)?;
                (
                    Index::new_prebuilt(&index_path, true)?,
                    active.manifest.objects.clone(),
                    true,
                )
            }
            _ => (
                Index::new(&index_path, &mut self.property)?,
                BTreeMap::new(),
                false,
            ),
        };

        // Before training, rebuild the small object repository from the previous
        // generation. The native remove/insert graph APIs are for trained indexes.
        if !trained && let Some(active) = &self.active {
            let current = active
                .index
                .lock()
                .map_err(|_| anyhow!("QBG index lock was poisoned"))?;
            for (uuid, record) in &active.manifest.objects {
                if !self.pending.contains_key(uuid) {
                    let vector = current.get_object(record.oid as usize)?;
                    let oid = u32::try_from(candidate.append(&vector)?)
                        .context("QBG object ID overflow")?;
                    objects.insert(
                        uuid.clone(),
                        Record {
                            oid,
                            timestamp: record.timestamp,
                        },
                    );
                }
            }
        }
        for (uuid, operation) in &self.pending {
            if let Some(record) = objects.remove(uuid) {
                candidate.remove(record.oid as usize)?;
            }
            if let Mutation::Put { vector, timestamp } = operation {
                let oid = if trained {
                    candidate.insert(vector)?
                } else {
                    candidate.append(vector)?
                };
                let oid = u32::try_from(oid).context("QBG object ID overflow")?;
                objects.insert(
                    uuid.clone(),
                    Record {
                        oid,
                        timestamp: *timestamp,
                    },
                );
            }
        }
        candidate.save_index()?;
        candidate.close_index();
        let train = !trained && objects.len() >= self.min_training_vectors;
        if train {
            candidate.build_index(&index_path, &mut self.property)?;
        }
        let trained = trained || train;
        candidate.open_index(&index_path, trained)?;
        let next = Generation::new(
            candidate,
            Manifest {
                version: 1,
                generation,
                dimension: self.dimension,
                trained,
                objects,
            },
            Some(staging),
        )?;
        self.active = Some(next);
        self.pending.clear();
        Ok(())
    }

    fn save(&mut self) -> Result<()> {
        let Some(active) = self.active.as_mut() else {
            return Ok(());
        };
        if self.saved.as_ref() == Some(&active.manifest.generation) {
            return Ok(());
        }
        if active.staging.is_some() {
            let generation_dir = self.root.join(&active.manifest.generation);
            sync_index(&generation_dir)?;
            // Persist the generation directory entry before publishing a pointer to it.
            File::open(&self.root)?.sync_all()?;
            let manifest = Builder::new()
                .prefix(".manifest-")
                .tempfile_in(&self.root)?;
            publish_manifest(manifest, &active.manifest, &self.root.join(MANIFEST))?;
            // The manifest points here now. Never let TempDir delete this generation,
            // even if the fsync following the rename reports an error.
            if let Some(staging) = active.staging.take() {
                let _kept_path = staging.keep();
            }
        }
        File::open(&self.root)?.sync_all()?;
        if let Some(previous) = self.saved.replace(active.manifest.generation.clone()) {
            if let Err(err) = fs::remove_dir_all(self.root.join(previous)) {
                log::warn!("could not prune previous QBG generation: {err}");
            }
        }
        Ok(())
    }
}

fn option<T: serde::de::DeserializeOwned>(settings: &Config, key: &str, default: T) -> Result<T> {
    match settings.get(key) {
        Ok(value) => Ok(value),
        Err(config::ConfigError::NotFound(_)) => Ok(default),
        Err(err) => Err(err).with_context(|| key.to_owned()),
    }
}

fn valid_generation(name: &str) -> Result<&str> {
    let suffix = name
        .strip_prefix(GENERATION_PREFIX)
        .context("invalid QBG generation name")?;
    ensure!(
        !suffix.is_empty() && suffix.bytes().all(|byte| byte.is_ascii_alphanumeric()),
        "invalid QBG generation name"
    );
    Ok(name)
}

fn native_path(path: &Path) -> Result<String> {
    let path = path.to_str().context("QBG index path is not UTF-8")?;
    ensure!(!path.contains('\0'), "QBG index path contains NUL");
    Ok(path.to_owned())
}

fn copy_index(src: &Path, dst: &Path) -> Result<()> {
    fs::create_dir(dst)?;
    for entry in fs::read_dir(src)? {
        let entry = entry?;
        let kind = entry.file_type()?;
        let target = dst.join(entry.file_name());
        if kind.is_dir() {
            copy_index(&entry.path(), &target)?;
        } else if kind.is_file() {
            fs::copy(entry.path(), target)?;
        } else {
            bail!(
                "unsupported file in QBG generation: {}",
                entry.path().display()
            );
        }
    }
    Ok(())
}

fn sync_index(path: &Path) -> Result<()> {
    for entry in fs::read_dir(path)? {
        let entry = entry?;
        if entry.file_type()?.is_dir() {
            sync_index(&entry.path())?;
        } else {
            File::open(entry.path())?.sync_all()?;
        }
    }
    File::open(path)?.sync_all()?;
    Ok(())
}

fn publish_manifest(mut file: NamedTempFile, manifest: &Manifest, path: &Path) -> Result<()> {
    serde_json::to_writer(&mut file, manifest)?;
    file.as_file().sync_all()?;
    file.persist(path).map_err(|err| err.error)?;
    Ok(())
}

fn timestamp(value: i64) -> i64 {
    if value == 0 {
        SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .unwrap_or_default()
            .as_nanos()
            .min(i64::MAX as u128) as i64
    } else {
        value
    }
}

fn backend(err: impl std::fmt::Display) -> Error {
    Error::Backend {
        message: err.to_string(),
    }
}

impl ANN for Service {
    fn exists(&self, uuid: String) -> bool {
        self.visible(&uuid)
    }

    fn create_index(&mut self) -> Result<(), Error> {
        if self.pending.is_empty() {
            return Err(Error::UncommittedIndexNotFound {});
        }
        self.build().map_err(backend)
    }

    fn save_index(&mut self) -> Result<(), Error> {
        self.save().map_err(backend)
    }

    fn insert(&mut self, uuid: String, vector: Vec<f32>, ts: i64) -> Result<(), Error> {
        if uuid.is_empty() {
            return Err(Error::UUIDNotFound { uuid });
        }
        self.validate_vector(&vector)?;
        if self.visible(&uuid) {
            return Err(Error::UUIDAlreadyExists { uuid });
        }
        let ts = timestamp(ts);
        if self
            .current_timestamp(&uuid)
            .is_some_and(|previous| ts < previous)
        {
            return Ok(());
        }
        self.pending.insert(
            uuid,
            Mutation::Put {
                vector,
                timestamp: ts,
            },
        );
        Ok(())
    }

    fn insert_multiple(&mut self, vectors: HashMap<String, Vec<f32>>) -> Result<(), Error> {
        let ts = timestamp(0);
        for (uuid, vector) in vectors {
            self.insert(uuid, vector, ts)?;
        }
        Ok(())
    }

    fn update(&mut self, uuid: String, vector: Vec<f32>, ts: i64) -> Result<(), Error> {
        self.validate_vector(&vector)?;
        if !self.visible(&uuid) {
            return Err(Error::ObjectIDNotFound { uuid });
        }
        let ts = timestamp(ts);
        if self
            .current_timestamp(&uuid)
            .is_some_and(|previous| ts < previous)
        {
            return Ok(());
        }
        self.pending.insert(
            uuid,
            Mutation::Put {
                vector,
                timestamp: ts,
            },
        );
        Ok(())
    }

    fn update_multiple(&mut self, vectors: HashMap<String, Vec<f32>>) -> Result<(), Error> {
        let ts = timestamp(0);
        for (uuid, vector) in vectors {
            self.update(uuid, vector, ts)?;
        }
        Ok(())
    }

    fn ready_for_update(&mut self, uuid: String, vector: Vec<f32>, _ts: i64) -> Result<(), Error> {
        self.validate_vector(&vector)?;
        if !self.visible(&uuid) {
            return Err(Error::ObjectIDNotFound { uuid });
        }
        Ok(())
    }

    fn remove(&mut self, uuid: String, ts: i64) -> Result<(), Error> {
        if !self.visible(&uuid) {
            return Err(Error::ObjectIDNotFound { uuid });
        }
        let ts = timestamp(ts);
        if self
            .current_timestamp(&uuid)
            .is_some_and(|previous| ts < previous)
        {
            return Ok(());
        }
        self.pending
            .insert(uuid, Mutation::Delete { timestamp: ts });
        Ok(())
    }

    fn remove_multiple(&mut self, uuids: Vec<String>) -> Result<(), Error> {
        let ts = timestamp(0);
        for uuid in uuids {
            self.remove(uuid, ts)?;
        }
        Ok(())
    }

    fn search(
        &self,
        vector: Vec<f32>,
        k: u32,
        epsilon: f32,
        radius: f32,
    ) -> Result<search::Response, Error> {
        self.validate_vector(&vector)?;
        let active = self.active.as_ref().ok_or(Error::EmptySearchResult {})?;
        let k = (k as usize).min(active.ids.len());
        if k == 0 {
            return Err(Error::EmptySearchResult {});
        }
        if !epsilon.is_finite() || !radius.is_finite() {
            return Err(Error::InvalidVector {});
        }
        let index = active.index.lock().map_err(backend)?;
        let mut results = Vec::with_capacity(k);
        if active.manifest.trained {
            for (oid, distance) in index.search(&vector, k, radius, epsilon).map_err(backend)? {
                let id = active.ids.get(&oid).ok_or_else(|| {
                    backend(anyhow!(
                        "QBG returned object ID {oid} absent from its manifest"
                    ))
                })?;
                results.push(Distance {
                    id: id.clone(),
                    distance,
                });
            }
        } else {
            // Below the training threshold this is a bounded exact L2 scan.
            for (id, record) in &active.manifest.objects {
                let object = index.get_object(record.oid as usize).map_err(backend)?;
                let distance = vector
                    .iter()
                    .zip(object)
                    .map(|(&a, b)| {
                        let diff = f64::from(a) - f64::from(b);
                        diff * diff
                    })
                    .sum::<f64>()
                    .sqrt() as f32;
                if radius < 0.0 || distance <= radius {
                    results.push(Distance {
                        id: id.clone(),
                        distance,
                    });
                }
            }
            results.sort_by(|left, right| {
                left.distance
                    .total_cmp(&right.distance)
                    .then_with(|| left.id.cmp(&right.id))
            });
            results.truncate(k);
        }
        if results.is_empty() {
            return Err(Error::EmptySearchResult {});
        }
        Ok(search::Response {
            request_id: String::new(),
            results,
        })
    }

    fn get_object(&self, uuid: String) -> Result<(Vec<f32>, i64), Error> {
        match self.pending.get(&uuid) {
            Some(Mutation::Put { vector, timestamp }) => return Ok((vector.clone(), *timestamp)),
            Some(Mutation::Delete { .. }) => return Err(Error::ObjectIDNotFound { uuid }),
            None => {}
        }
        let (active, record) = self
            .active
            .as_ref()
            .and_then(|active| {
                active
                    .manifest
                    .objects
                    .get(&uuid)
                    .map(|record| (active, record))
            })
            .ok_or(Error::ObjectIDNotFound { uuid })?;
        Ok((
            active
                .index
                .lock()
                .map_err(backend)?
                .get_object(record.oid as usize)
                .map_err(backend)?,
            record.timestamp,
        ))
    }

    fn get_dimension_size(&self) -> usize {
        self.dimension
    }

    fn len(&self) -> u32 {
        self.active
            .as_ref()
            .map_or(0, |g| g.ids.len().try_into().unwrap_or(u32::MAX))
    }

    fn insert_vqueue_buffer_len(&self) -> u32 {
        self.pending
            .values()
            .filter(|m| matches!(m, Mutation::Put { .. }))
            .count()
            .try_into()
            .unwrap_or(u32::MAX)
    }

    fn delete_vqueue_buffer_len(&self) -> u32 {
        self.pending
            .values()
            .filter(|m| matches!(m, Mutation::Delete { .. }))
            .count()
            .try_into()
            .unwrap_or(u32::MAX)
    }

    fn is_indexing(&self) -> bool {
        false
    } // IndexInfo waits for the service write lock.
    fn is_saving(&self) -> bool {
        false
    }
}
