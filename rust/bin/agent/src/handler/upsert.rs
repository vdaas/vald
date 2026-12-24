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
    payload::v1::{object, upsert},
    vald::v1::upsert_server,
};
use std::sync::Arc;
use tokio::sync::RwLock;
use tonic::{Code, Status};
use tonic_types::StatusExt;

use super::common::{bidirectional_stream, build_error_details};

async fn upsert(
    s: Arc<RwLock<dyn algorithm::ANN>>,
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
        let mut s_inner = s.write().await;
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
        let result = if s_inner.exists(uuid.clone()) {
            s_inner.update(uuid.clone(), vec.vector, config.timestamp)
        } else {
            s_inner.insert(uuid.clone(), vec.vector, config.timestamp)
        };
        match result {
            Ok(()) => Ok(object::Location {
                name: name.to_owned(),
                uuid,
                ips: vec![ip.to_owned()],
            }),
            Err(err) => {
                let code = match err {
                    algorithm::Error::InvalidVector {} => Code::InvalidArgument,
                    algorithm::Error::UUIDAlreadyExists { .. } => Code::AlreadyExists,
                    algorithm::Error::ObjectIDNotFound { .. } => Code::NotFound,
                    _ => Code::Internal,
                };
                let resource_type = format!("{resource_type}/qbg.Upsert");
                let resource_name = format!("{api_name}: {name}({ip})");
                let details = build_error_details(
                    &err,
                    domain,
                    &uuid,
                    request.encode_to_vec(),
                    &resource_type,
                    &resource_name,
                    None,
                );
                Err(Status::with_error_details(code, err.to_string(), details))
            }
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
        let requests = request.into_inner().requests;
        let mut locations = Vec::with_capacity(requests.len());
        for request in requests {
            locations.push(
                upsert(
                    self.s.clone(),
                    &self.resource_type,
                    &self.api_name,
                    &self.name,
                    &self.ip,
                    &request,
                )
                .await?,
            );
        }
        Ok(tonic::Response::new(object::Locations { locations }))
    }
}
