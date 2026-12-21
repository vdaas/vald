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

use algorithm::Error;
#[cfg(feature = "qbg")]
use algorithm::MultiError;
use anyhow::Result;
use config::Config;
#[cfg(feature = "qbg")]
use proto::payload::v1::object::Distance;
use proto::payload::v1::search;
#[cfg(feature = "qbg")]
use qbg::{index::Index, property::Property};
use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;
#[cfg(feature = "qbg")]
use std::time::{SystemTime, UNIX_EPOCH};
#[cfg(feature = "zvec")]
use zvec::Service as ZVecService;

#[cfg(feature = "qbg")]
fn now_nanos() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_nanos()
        .min(i64::MAX as u128) as i64
}

mod handler;
mod middleware;

#[derive(Debug)]
struct _MockService {
    dim: usize,
}

impl algorithm::ANN for _MockService {
    fn exists(&self, _uuid: String) -> bool {
        todo!()
    }

    fn create_index(&mut self) -> Result<(), Error> {
        todo!()
    }

    fn save_index(&mut self) -> Result<(), Error> {
        todo!()
    }

    fn insert(&mut self, _uuid: String, _vector: Vec<f32>, _ts: i64) -> Result<(), Error> {
        todo!()
    }

    fn insert_multiple(&mut self, _vectors: HashMap<String, Vec<f32>>) -> Result<(), Error> {
        todo!()
    }

    fn update(&mut self, _uuid: String, _vector: Vec<f32>, _ts: i64) -> Result<(), Error> {
        todo!()
    }

    fn update_multiple(&mut self, _vectors: HashMap<String, Vec<f32>>) -> Result<(), Error> {
        todo!()
    }

    fn ready_for_update(
        &mut self,
        _uuid: String,
        _vector: Vec<f32>,
        _ts: i64,
    ) -> Result<(), Error> {
        todo!()
    }

    fn remove(&mut self, _uuid: String, _ts: i64) -> Result<(), Error> {
        todo!()
    }

    fn remove_multiple(&mut self, _uuids: Vec<String>) -> Result<(), Error> {
        todo!()
    }

    fn search(
        &self,
        vector: Vec<f32>,
        _k: u32,
        _epsilon: f32,
        _radius: f32,
    ) -> Result<search::Response, Error> {
        Err(Error::IncompatibleDimensionSize {
            got: vector.len() as usize,
            want: self.dim,
        }
        .into())
    }

    fn get_object(&self, _uuid: String) -> Result<(Vec<f32>, i64), Error> {
        todo!()
    }

    fn get_dimension_size(&self) -> usize {
        self.dim
    }

    fn len(&self) -> u32 {
        todo!()
    }

    fn insert_vqueue_buffer_len(&self) -> u32 {
        todo!()
    }

    fn delete_vqueue_buffer_len(&self) -> u32 {
        todo!()
    }

    fn is_indexing(&self) -> bool {
        todo!()
    }

    fn is_saving(&self) -> bool {
        todo!()
    }
}

#[cfg(feature = "qbg")]
struct QBGService {
    path: String,
    index: Index,
    property: Property,
}

#[cfg(feature = "qbg")]
impl QBGService {
    fn new(settings: Config) -> Self {
        let path = settings
            .get::<String>("qbg.index_path")
            .unwrap_or("index".to_string());
        let mut property = Property::new();
        property.init_qbg_construction_parameters();
        property.set_qbg_construction_parameters(
            settings.get::<usize>("qbg.extended_dimension").unwrap_or(0),
            settings.get::<usize>("qbg.dimension").unwrap_or(0),
            settings
                .get::<usize>("qbg.number_of_subvectors")
                .unwrap_or(1),
            settings.get::<usize>("qbg.number_of_blobs").unwrap_or(0),
            settings.get::<i32>("qbg.internal_data_type").unwrap_or(1),
            settings.get::<i32>("qbg.data_type").unwrap_or(1),
            settings.get::<i32>("qbg.distance_type").unwrap_or(1),
        );
        property.init_qbg_build_parameters();
        property.set_qbg_build_parameters(
            settings
                .get::<i32>("qbg.hierarchical_clustering_init_mode")
                .unwrap_or(2),
            settings
                .get::<usize>("qbg.number_of_first_objects")
                .unwrap_or(0),
            settings
                .get::<usize>("qbg.number_of_first_clusters")
                .unwrap_or(0),
            settings
                .get::<usize>("qbg.number_of_second_objects")
                .unwrap_or(0),
            settings
                .get::<usize>("qbg.number_of_second_clusters")
                .unwrap_or(0),
            settings
                .get::<usize>("qbg.number_of_third_clusters")
                .unwrap_or(0),
            settings
                .get::<usize>("qbg.number_of_objects")
                .unwrap_or(1000),
            settings
                .get::<usize>("qbg.number_of_subvectors")
                .unwrap_or(1),
            settings
                .get::<i32>("qbg.optimization_clustering_init_mode")
                .unwrap_or(2),
            settings
                .get::<usize>("qbg.rotation_iteration")
                .unwrap_or(2000),
            settings
                .get::<usize>("qbg.subvector_iteration")
                .unwrap_or(400),
            settings.get::<usize>("qbg.number_of_matrices").unwrap_or(3),
            settings.get::<bool>("qbg.rotation").unwrap_or(true),
            settings.get::<bool>("qbg.repositioning").unwrap_or(false),
        );
        let index = Index::new(&path, &mut property).unwrap();
        QBGService {
            path,
            index,
            property,
        }
    }
}

#[cfg(feature = "qbg")]
impl algorithm::ANN for QBGService {
    fn exists(&self, _uuid: String) -> bool {
        // convert uuid to id
        let id = 1;
        let result = self.index.get_object(id);
        match result {
            Ok(_vec) => true,
            Err(_err) => false,
        }
    }

    fn create_index(&mut self) -> Result<(), Error> {
        self.index
            .build_index(&self.path, &mut self.property)
            .unwrap();
        Ok(())
    }

    fn save_index(&mut self) -> Result<(), Error> {
        self.index.save_index().unwrap();
        Ok(())
    }

    fn insert(&mut self, _uuid: String, vector: Vec<f32>, _ts: i64) -> Result<(), Error> {
        let _i = self.index.append(vector.as_slice()).unwrap();
        Ok(())
    }

    fn insert_multiple(&mut self, vectors: HashMap<String, Vec<f32>>) -> Result<(), Error> {
        let mut uuids: Vec<String> = vec![];
        for (uuid, vec) in vectors {
            let result = self.insert(uuid, vec, now_nanos());
            match result {
                Ok(()) => continue,
                Err(err) => match err {
                    Error::UUIDAlreadyExists { uuid } => uuids.push(uuid),
                    _ => return Err(err),
                },
            }
        }
        if !uuids.is_empty() {
            return Err(Error::new_uuid_already_exists(uuids));
        }
        Ok(())
    }

    fn update(&mut self, uuid: String, vector: Vec<f32>, ts: i64) -> Result<(), Error> {
        self.remove(uuid.clone(), ts)?;
        self.insert(uuid, vector, ts)?;
        Ok(())
    }

    fn update_multiple(&mut self, mut vectors: HashMap<String, Vec<f32>>) -> Result<(), Error> {
        let mut uuids: Vec<String> = vec![];
        for (uuid, vec) in vectors.clone() {
            let result = self.ready_for_update(uuid.clone(), vec, now_nanos());
            match result {
                Ok(()) => uuids.push(uuid),
                Err(_err) => {
                    let _ = vectors.remove(&uuid);
                }
            }
        }
        self.remove_multiple(uuids.clone())?;
        self.insert_multiple(vectors)
    }

    fn ready_for_update(&mut self, uuid: String, vector: Vec<f32>, ts: i64) -> Result<(), Error> {
        if uuid.len() == 0 {
            return Err(Error::UUIDNotFound {
                uuid: "0".to_string(),
            });
        }
        if vector.len() != self.get_dimension_size() {
            return Err(Error::InvalidDimensionSize {
                uuid: uuid,
                current: vector.len().to_string(),
                limit: self.get_dimension_size().to_string(),
            });
        }
        let (ovec, ots) = self.get_object(uuid.clone())?;
        if (vector.len() != ovec.len()) || (vector != ovec) {
            return Ok(());
        }
        if ots < ts {
            self.update(uuid.clone(), vector, ts)?;
            return Ok(());
        }
        Err(Error::UUIDAlreadyExists { uuid })
    }

    fn remove(&mut self, _uuid: String, _ts: i64) -> Result<(), Error> {
        // convert uuid to id
        let id = 1;
        self.index.remove(id).unwrap();
        Ok(())
    }

    fn remove_multiple(&mut self, uuids: Vec<String>) -> Result<(), Error> {
        let mut ids: Vec<String> = vec![];
        for uuid in uuids {
            let result = self.remove(uuid, now_nanos());
            match result {
                Ok(()) => continue,
                Err(err) => match err {
                    Error::ObjectIDNotFound { uuid } => ids.push(uuid),
                    _ => return Err(err),
                },
            }
        }
        if !ids.is_empty() {
            return Err(Error::new_object_id_not_found(ids));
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
        let vec = self
            .index
            .search(vector.as_slice(), k as usize, radius, epsilon)
            .unwrap();
        let results: Vec<Distance> = vec
            .into_iter()
            .map(|x| Distance {
                id: x.0.to_string(),
                distance: x.1,
            })
            .collect();
        let res = search::Response {
            request_id: "".to_string(),
            results: results,
        };
        Ok(res)
    }

    fn get_object(&self, _uuid: String) -> Result<(Vec<f32>, i64), Error> {
        // convert uuid to id
        let id = 1;
        let vec = self.index.get_object(id).unwrap();
        // get timestamp
        let ts: i64 = 0;
        Ok((vec.to_vec(), ts))
    }

    fn get_dimension_size(&self) -> usize {
        self.index.get_dimension().unwrap_or_default()
    }

    fn len(&self) -> u32 {
        todo!()
    }

    fn insert_vqueue_buffer_len(&self) -> u32 {
        todo!()
    }

    fn delete_vqueue_buffer_len(&self) -> u32 {
        todo!()
    }

    fn is_indexing(&self) -> bool {
        todo!()
    }

    fn is_saving(&self) -> bool {
        todo!()
    }
}

fn parse_duration_from_string(input: &str) -> Option<Duration> {
    if input.len() < 2 {
        return None;
    }
    let last_char = match input.chars().last() {
        Some(c) => c,
        None => return None,
    };
    if last_char.is_numeric() {
        return None;
    }

    let (value, unit) = input.split_at(input.len() - 1);
    let num: u64 = match value.parse() {
        Ok(n) => n,
        Err(_) => return None,
    };
    match unit {
        "s" => Some(Duration::from_secs(num)),
        "m" => Some(Duration::from_secs(num * 60)),
        "h" => Some(Duration::from_secs(num * 60 * 60)),
        _ => None,
    }
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let addr = "0.0.0.0:8081".parse()?;
    let settings = Config::builder()
        .add_source(config::File::with_name("/etc/server/config.yaml"))
        .build()
        .unwrap();
    let _logger =
        flexi_logger::Logger::try_with_str(settings.get::<String>("logging.level")?)?.start()?;
    let algorithm = settings
        .get::<String>("algorithm")
        .unwrap_or_else(|_| "qbg".to_string())
        .to_lowercase();
    let (service, agent_name): (Box<dyn algorithm::ANN>, &str) = match algorithm.as_str() {
        #[cfg(feature = "zvec")]
        "zvec" => {
            let path = settings
                .get::<String>("zvec.index_path")
                .unwrap_or_else(|_| "/var/lib/vald/zvec".to_string());
            let dimension = settings.get::<usize>("zvec.dimension").unwrap_or(784);
            let fields = settings
                .get_array("zvec.fields")
                .unwrap_or_default()
                .into_iter()
                .filter_map(|value| value.into_string().ok())
                .collect();
            let fts_fields = settings
                .get_array("zvec.fts_fields")
                .unwrap_or_default()
                .into_iter()
                .filter_map(|value| value.into_string().ok())
                .collect();
            (
                Box::new(ZVecService::new(&path, dimension, fields, fts_fields)?),
                "agent-zvec",
            )
        }
        #[cfg(feature = "qbg")]
        "qbg" => (Box::new(QBGService::new(settings.clone())), "agent-qbg"),
        #[cfg(not(feature = "zvec"))]
        "zvec" => return Err("Rust agent was built without the zvec feature".into()),
        #[cfg(not(feature = "qbg"))]
        "qbg" => return Err("Rust agent was built without the qbg feature".into()),
        name => {
            return Err(format!("unsupported Rust agent algorithm: {name}").into());
        }
    };
    let agent = Arc::new(handler::Agent::new(
        service,
        agent_name,
        "127.0.0.1",
        "vald/internal/core/algorithm",
        "vald-agent",
        10,
    ));

    let mut grpc_key = String::new();
    for i in 0..settings.get_array("server_config.servers")?.len() {
        let name = settings.get::<String>(format!("server_config.servers[{i}].name").as_str())?;
        match name.as_str() {
            "grpc" => {
                grpc_key = format!("server_config.servers[{i}]");
            }
            _ => {}
        }
    }

    let mut builder = tonic::transport::Server::builder();
    if let Some(duration) = parse_duration_from_string(
        settings
            .get::<String>(format!("{grpc_key}.grpc.keepalive.max_conn_age").as_str())?
            .as_str(),
    ) {
        builder = builder.max_connection_age(duration);
    }
    if let Some(duration) = parse_duration_from_string(
        settings
            .get::<String>(format!("{grpc_key}.grpc.connection_timeout").as_str())?
            .as_str(),
    ) {
        builder = builder.timeout(duration);
    }

    let mut accessloginterceptor: Option<()> = None;
    let mut metricinterceptor: Option<()> = None;
    for i in 0..settings
        .get_array(format!("{grpc_key}.grpc.interceptors").as_str())?
        .len()
    {
        let name = settings.get::<String>(format!("{grpc_key}.grpc.interceptors[{i}]").as_str())?;
        match name.to_lowercase().as_str() {
            "accessloginterceptor" | "accesslog" => accessloginterceptor = Some(()),
            "metricinterceptor" | "metric" => metricinterceptor = Some(()),
            _ => {}
        }
    }
    let layer = tower::ServiceBuilder::new()
        .option_layer(accessloginterceptor.map(|_| middleware::AccessLogMiddlewareLayer::default()))
        .option_layer(metricinterceptor.map(|_| middleware::MetricMiddlewareLayer::default()))
        .into_inner();

    // Go configuration uses zero to leave these limits at their defaults.
    // Tonic treats an explicit zero as a hard limit, preventing RPCs entirely.
    let max_header_list_size =
        settings.get::<u32>(format!("{grpc_key}.grpc.max_header_list_size").as_str())?;
    if max_header_list_size > 0 {
        builder = builder.http2_max_header_list_size(max_header_list_size);
    }
    let max_concurrent_streams =
        settings.get::<u32>(format!("{grpc_key}.grpc.max_concurrent_streams").as_str())?;
    if max_concurrent_streams > 0 {
        builder = builder.max_concurrent_streams(max_concurrent_streams);
    }
    let max_receive_message_size = match settings
        .get::<usize>(format!("{grpc_key}.grpc.max_receive_message_size").as_str())?
    {
        0 => 4 * 1024 * 1024,
        size => size,
    };
    let max_send_message_size =
        match settings.get::<usize>(format!("{grpc_key}.grpc.max_send_message_size").as_str())? {
            0 => usize::MAX,
            size => size,
        };

    builder
        .initial_stream_window_size(
            settings.get::<u32>(format!("{grpc_key}.grpc.initial_window_size").as_str())?,
        )
        .initial_connection_window_size(
            settings.get::<u32>(format!("{grpc_key}.grpc.initial_conn_window_size").as_str())?,
        )
        .http2_keepalive_interval(parse_duration_from_string(
            settings
                .get::<String>(format!("{grpc_key}.grpc.keepalive.time").as_str())?
                .as_str(),
        ))
        .http2_keepalive_timeout(parse_duration_from_string(
            settings
                .get::<String>(format!("{grpc_key}.grpc.keepalive.timeout").as_str())?
                .as_str(),
        ))
        .layer(layer)
        .add_service(
            proto::core::v1::agent_server::AgentServer::from_arc(Arc::clone(&agent))
                .max_decoding_message_size(max_receive_message_size)
                .max_encoding_message_size(max_send_message_size),
        )
        .add_service(
            proto::vald::v1::index_server::IndexServer::from_arc(Arc::clone(&agent))
                .max_decoding_message_size(max_receive_message_size)
                .max_encoding_message_size(max_send_message_size),
        )
        .add_service(
            proto::vald::v1::insert_server::InsertServer::from_arc(Arc::clone(&agent))
                .max_decoding_message_size(max_receive_message_size)
                .max_encoding_message_size(max_send_message_size),
        )
        .add_service(
            proto::vald::v1::object_server::ObjectServer::from_arc(Arc::clone(&agent))
                .max_decoding_message_size(max_receive_message_size)
                .max_encoding_message_size(max_send_message_size),
        )
        .add_service(
            proto::vald::v1::remove_server::RemoveServer::from_arc(Arc::clone(&agent))
                .max_decoding_message_size(max_receive_message_size)
                .max_encoding_message_size(max_send_message_size),
        )
        .add_service(
            proto::vald::v1::search_server::SearchServer::from_arc(Arc::clone(&agent))
                .max_decoding_message_size(max_receive_message_size)
                .max_encoding_message_size(max_send_message_size),
        )
        .add_service(
            proto::vald::v1::update_server::UpdateServer::from_arc(Arc::clone(&agent))
                .max_decoding_message_size(max_receive_message_size)
                .max_encoding_message_size(max_send_message_size),
        )
        .add_service(
            proto::vald::v1::upsert_server::UpsertServer::from_arc(Arc::clone(&agent))
                .max_decoding_message_size(max_receive_message_size)
                .max_encoding_message_size(max_send_message_size),
        )
        .serve(addr)
        .await?;

    Ok(())
}
