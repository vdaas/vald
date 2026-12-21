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
use log::{info, warn};
use prost::Message;
use proto::{
    payload::v1::{insert, object, update, upsert},
    vald::v1::{insert_server::Insert, update_server::Update, upsert_server},
};
use std::sync::Arc;
use tokio::sync::RwLock;
use tonic::{Code, Status};
use tonic_types::StatusExt;

use super::common::{bidirectional_stream, build_error_details};
use super::insert::insert as insert_fn;
use super::update::update as update_fn;

async fn upsert(
    s: Arc<RwLock<Box<dyn algorithm::ANN>>>,
    resource_type: &str,
    api_name: &str,
    name: &str,
    ip: &str,
    request: &upsert::Request,
) -> Result<object::Location, Status> {
    let config = match request.config.clone() {
        Some(cfg) => cfg,
        None => return Err(Status::invalid_argument("Missing configuration in request")),
    };
    let hostname = super::common::get_hostname();
    let domain = hostname.as_str();
    {
        let vec = match request.vector.clone() {
            Some(v) => v,
            None => return Err(Status::invalid_argument("Missing vector in request")),
        };
        let s_inner = s.read().await;
        let uuid = vec.id.clone();
        if vec.vector.len() != s_inner.get_dimension_size() {
            let err = Error::IncompatibleDimensionSize {
                got: vec.vector.len(),
                want: s_inner.get_dimension_size(),
            };
            let resource_type = format!("{}/qbg.Upsert", resource_type);
            let resource_name = format!("{}: {}({})", api_name, name, ip);
            let err_details = build_error_details(
                err,
                domain,
                &vec.id,
                request.encode_to_vec(),
                &resource_type,
                &resource_name,
                Some("vector dimension size"),
            );
            let status = Status::with_error_details(
                Code::InvalidArgument,
                "Upsert API Incompatible Dimension Size detected",
                err_details,
            );
            warn!("{:?}", status);
            return Err(status);
        }
        if uuid.len() == 0 {
            let err = Error::InvalidUUID { uuid: uuid.clone() };
            let resource_type = format!("{}/qbg.Upsert", resource_type);
            let resource_name = format!("{}: {}({})", api_name, name, ip);
            let err_details = build_error_details(
                err,
                domain,
                &uuid,
                request.encode_to_vec(),
                &resource_type,
                &resource_name,
                Some("uuid"),
            );
            let status = Status::with_error_details(
                Code::InvalidArgument,
                format!("Upsert API invalid argument for uuid \"{}\" detected", uuid),
                err_details,
            );
            warn!("{:?}", status);
            return Err(status);
        }
        let rt_name;
        let result;
        let exists = s_inner.exists(uuid.clone());
        // The insert and update handlers take the write lock.
        drop(s_inner);
        if exists {
            result = update_fn(
                s.clone(),
                resource_type,
                api_name,
                name,
                ip,
                &update::Request {
                    vector: Some(vec),
                    config: Some(update::Config {
                        skip_strict_exist_check: true,
                        filters: config.filters,
                        timestamp: config.timestamp,
                        disable_balanced_update: config.disable_balanced_update,
                    }),
                },
            )
            .await;
            rt_name = format!("{}{}", "/qbg.Upsert", "/qbg.Update");
        } else {
            result = insert_fn(
                s.clone(),
                resource_type,
                api_name,
                name,
                ip,
                &insert::Request {
                    vector: Some(vec),
                    config: Some(insert::Config {
                        skip_strict_exist_check: true,
                        filters: config.filters,
                        timestamp: config.timestamp,
                        options: vec![],
                    }),
                },
            )
            .await;
            rt_name = format!("{}{}", "/qbg.Upsert", "/qbg.Insert");
        }
        match result {
            Err(st) => {
                let status = match st.code() {
                    Code::Aborted
                    | Code::Cancelled
                    | Code::DeadlineExceeded
                    | Code::AlreadyExists
                    | Code::NotFound
                    | Code::Ok
                    | Code::Unimplemented => return Err(st),
                    _ => {
                        let resource_type = format!("{}{}", resource_type, rt_name);
                        let resource_name = format!("{}: {}({})", api_name, name, ip);
                        let err_details = build_error_details(
                            st.get_details_error_info().unwrap().reason,
                            domain,
                            &uuid,
                            request.encode_to_vec(),
                            &resource_type,
                            &resource_name,
                            None,
                        );
                        Status::with_error_details(st.code(), st.message(), err_details)
                    }
                };
                Err(status)
            }
            Ok(res) => Ok(res),
        }
    }
}

#[tonic::async_trait]
impl upsert_server::Upsert for super::Agent {
    async fn upsert(
        &self,
        request: tonic::Request<upsert::Request>,
    ) -> std::result::Result<tonic::Response<object::Location>, tonic::Status> {
        info!("Recieved a request from {:?}", request.remote_addr());
        let request = request.get_ref();
        let s = self.s.clone();
        let resource_type = self.resource_type.clone();
        let name = self.name.clone();
        let ip = self.ip.clone();
        let api_name = self.api_name.clone();
        match upsert(s, &resource_type, &api_name, &name, &ip, request).await {
            Ok(location) => Ok(tonic::Response::new(location)),
            Err(e) => Err(e),
        }
    }

    #[doc = " Server streaming response type for the StreamUpsert method."]
    type StreamUpsertStream = crate::stream_type!(object::StreamLocation);

    #[doc = " A method to insert/update multiple vectors by bidirectional streaming.\n"]
    async fn stream_upsert(
        &self,
        request: tonic::Request<tonic::Streaming<upsert::Request>>,
    ) -> std::result::Result<tonic::Response<Self::StreamUpsertStream>, tonic::Status> {
        info!(
            "Received stream upsert request from {:?}",
            request.remote_addr()
        );
        let s = self.s.clone();
        let resource_type = self.resource_type.clone() + "/qbg.StreamUpsert";
        let name = self.name.clone();
        let ip = self.ip.clone();
        let api_name = self.api_name.clone();

        let process_fn = move |req: upsert::Request| {
            let s = s.clone();
            let resource_type = resource_type.clone();
            let name = name.clone();
            let ip = ip.clone();
            let api_name = api_name.clone();
            async move {
                match upsert(s, &resource_type, &api_name, &name, &ip, &req).await {
                    Ok(location) => Ok(object::StreamLocation {
                        payload: Some(object::stream_location::Payload::Location(location)),
                    }),
                    Err(status) => Err(status),
                }
            }
        };

        bidirectional_stream(request, self.stream_concurrency, process_fn).await
    }

    #[doc = " A method to insert/update multiple vectors in a single request.\n"]
    async fn multi_upsert(
        &self,
        request: tonic::Request<upsert::MultiRequest>,
    ) -> std::result::Result<tonic::Response<object::Locations>, tonic::Status> {
        info!("Recieved a request from {:?}", request.remote_addr());
        let mreq = request.get_ref();
        let hostname = super::common::get_hostname();
        let domain = hostname.as_str();
        {
            let s = self.s.read().await;
            let mut ireqs = insert::MultiRequest { requests: vec![] };
            let mut ureqs = update::MultiRequest { requests: vec![] };
            let mut ids = vec![];
            for req in mreq.requests.clone() {
                let vec = match req.vector.clone() {
                    Some(v) => v,
                    None => return Err(Status::invalid_argument("Missing vector in request")),
                };
                let config = match req.config.clone() {
                    Some(c) => c,
                    None => return Err(Status::invalid_argument("Missing config in request")),
                };
                if vec.vector.len() != s.get_dimension_size() {
                    let err = Error::IncompatibleDimensionSize {
                        got: vec.vector.len(),
                        want: s.get_dimension_size(),
                    };
                    let resource_type = self.resource_type.clone() + "/qbg.MultiUpsert";
                    let resource_name = format!("{}: {}({})", self.api_name, self.name, self.ip);
                    let err_details = build_error_details(
                        err,
                        domain,
                        &vec.id,
                        req.encode_to_vec(),
                        &resource_type,
                        &resource_name,
                        Some("vector dimension size"),
                    );
                    let status = Status::with_error_details(
                        Code::InvalidArgument,
                        "Upsert API Incompatible Dimension Size detected",
                        err_details,
                    );
                    warn!("{:?}", status);
                    return Err(status);
                }
                ids.push(vec.id.clone());
                let exists = s.exists(vec.id.clone());
                if exists {
                    ureqs.requests.push(update::Request {
                        vector: Some(vec),
                        config: Some(update::Config {
                            skip_strict_exist_check: true,
                            filters: config.filters,
                            timestamp: config.timestamp,
                            disable_balanced_update: config.disable_balanced_update,
                        }),
                    });
                } else {
                    ireqs.requests.push(insert::Request {
                        vector: Some(vec),
                        config: Some(insert::Config {
                            skip_strict_exist_check: true,
                            filters: config.filters,
                            timestamp: config.timestamp,
                            options: vec![],
                        }),
                    });
                }
            }

            drop(s);
            if ireqs.requests.len() <= 0 {
                let res = self.multi_update(tonic::Request::new(ureqs)).await?;
                return Ok(res);
            } else if ureqs.requests.len() <= 0 {
                let res = self.multi_insert(tonic::Request::new(ireqs)).await?;
                return Ok(res);
            } else {
                let ures = self.multi_update(tonic::Request::new(ureqs)).await?;
                let ires = self.multi_insert(tonic::Request::new(ireqs)).await?;

                let mut locs = object::Locations { locations: vec![] };
                let ilocs = ires.into_inner().locations;
                let ulocs = ures.into_inner().locations;
                if ulocs.len() == 0 {
                    locs.locations = ilocs;
                } else if ilocs.len() == 0 {
                    locs.locations = ulocs;
                } else {
                    locs.locations = [ilocs, ulocs].concat();
                }
                return Ok(tonic::Response::new(locs));
            }
        }
    }
}

#[cfg(all(test, feature = "zvec"))]
mod tests {
    use super::upsert_server::Upsert;
    use super::{object, upsert};
    use std::time::{Duration, SystemTime, UNIX_EPOCH};
    use tonic::Request;

    fn request(id: &str, value: f32, timestamp: i64) -> upsert::Request {
        upsert::Request {
            vector: Some(object::Vector {
                id: id.into(),
                vector: vec![value; 3],
                ..Default::default()
            }),
            config: Some(upsert::Config {
                timestamp,
                ..Default::default()
            }),
        }
    }

    #[tokio::test]
    async fn zvec_upsert_inserts_and_updates_without_holding_a_read_lock() {
        let path = std::env::temp_dir().join(format!(
            "vald-agent-upsert-{}-{}",
            std::process::id(),
            SystemTime::now()
                .duration_since(UNIX_EPOCH)
                .expect("clock")
                .as_nanos()
        ));
        let service = zvec::Service::new(path.to_str().expect("UTF-8 path"), 3, vec![], vec![])
            .expect("create Zvec collection");
        let agent = super::super::Agent::new(
            Box::new(service),
            "test-agent",
            "127.0.0.1",
            "test",
            "test",
            2,
        );
        let timeout = Duration::from_secs(5);
        for (value, timestamp) in [(1.0, 1), (2.0, 2)] {
            let location = tokio::time::timeout(
                timeout,
                agent.upsert(Request::new(request("first", value, timestamp))),
            )
            .await
            .expect("Upsert must release its read lock")
            .expect("upsert")
            .into_inner();
            assert_eq!(location.uuid, "first");
            assert_eq!(
                agent
                    .s
                    .read()
                    .await
                    .get_object("first".into())
                    .expect("first"),
                (vec![value; 3], timestamp)
            );
        }

        let mixed = upsert::MultiRequest {
            requests: vec![request("first", 3.0, 3), request("second", 4.0, 4)],
        };
        let locations = tokio::time::timeout(timeout, agent.multi_upsert(Request::new(mixed)))
            .await
            .expect("MultiUpsert must release its read lock")
            .expect("multi-upsert")
            .into_inner();
        let mut ids: Vec<_> = locations
            .locations
            .iter()
            .map(|loc| loc.uuid.as_str())
            .collect();
        ids.sort_unstable();
        assert_eq!(ids, ["first", "second"]);
        {
            let service = agent.s.read().await;
            assert_eq!(
                service.get_object("first".into()).expect("first").0,
                vec![3.0; 3]
            );
            assert_eq!(
                service.get_object("second".into()).expect("second"),
                (vec![4.0; 3], 4)
            );
        }
        drop(agent);
        std::fs::remove_dir_all(path).expect("remove test collection");
    }
}
