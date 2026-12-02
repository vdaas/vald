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

use defer::defer;
use observability::{ctx_span, tracer};
use opentelemetry::{
    Context, KeyValue,
    trace::{TraceContextExt, Tracer},
};
use proto::{
    meta::v1::meta_server,
    payload::v1::{Empty, meta},
};
use redb::{ReadableDatabase, ReadableTable};

#[tonic::async_trait]
impl meta_server::Meta for super::Meta {
    async fn get(
        &self,
        request: tonic::Request<meta::Key>,
    ) -> std::result::Result<tonic::Response<meta::Value>, tonic::Status> {
        let parent_ctx = request
            .extensions()
            .get::<Context>()
            .cloned()
            .unwrap_or_else(Context::new);
        let ctx = ctx_span!(&parent_ctx, "Meta::get");
        defer!(ctx.span().end());

        let key = request.into_inner().key;
        let db = self.db.clone();
        let key_bytes = key.as_bytes().to_vec();

        let value_opt = tokio::task::spawn_blocking(move || -> anyhow::Result<Option<Vec<u8>>> {
            let read_txn = db.begin_read()?;
            let table = read_txn.open_table(super::META_TABLE)?;
            Ok(table.get(key_bytes.as_slice())?.map(|g| g.value().to_vec()))
        })
        .await
        .map_err(|e| {
            ctx.span().add_event(
                "Task join error",
                vec![KeyValue::new("error", e.to_string())],
            );
            tonic::Status::internal(format!("Internal task error: {e}"))
        })?
        .map_err(|e| {
            ctx.span().add_event(
                "Database error",
                vec![KeyValue::new("error", e.to_string())],
            );
            tonic::Status::internal(format!("Database error: {e}"))
        })?;

        match value_opt {
            Some(value_bytes) => {
                ctx.span()
                    .add_event("Key found", vec![KeyValue::new("key", key)]);

                let any_value = proto::google::protobuf::Any {
                    type_url: "type.googleapis.com/your.package.MessageType".to_string(),
                    value: value_bytes,
                };
                let response = meta::Value {
                    value: Some(any_value),
                };

                Ok(tonic::Response::new(response))
            }
            None => {
                ctx.span()
                    .add_event("Key not found", vec![KeyValue::new("key", key)]);
                Err(tonic::Status::not_found("Key not found"))
            }
        }
    }

    async fn set(
        &self,
        request: tonic::Request<meta::KeyValue>,
    ) -> std::result::Result<tonic::Response<Empty>, tonic::Status> {
        let parent_ctx = request
            .extensions()
            .get::<Context>()
            .cloned()
            .unwrap_or_else(Context::new);
        let ctx = ctx_span!(&parent_ctx, "Meta::set");
        defer!(ctx.span().end());

        let key_value = request.into_inner();

        let key = match key_value.key {
            Some(k) => k.key,
            None => {
                ctx.span().add_event(
                    "Invalid argument",
                    vec![KeyValue::new("error", "Key is missing")],
                );
                return Err(tonic::Status::invalid_argument("Key is missing"));
            }
        };

        let value = match key_value.value {
            Some(v) => match v.value {
                Some(any_value) => any_value.value,
                None => {
                    ctx.span().add_event(
                        "Invalid argument",
                        vec![KeyValue::new("error", "Value is missing")],
                    );
                    return Err(tonic::Status::invalid_argument("Value is missing"));
                }
            },
            None => {
                ctx.span().add_event(
                    "Invalid argument",
                    vec![KeyValue::new("error", "Value is missing")],
                );
                return Err(tonic::Status::invalid_argument("Value is missing"));
            }
        };

        let db = self.db.clone();
        let key_bytes = key.as_bytes().to_vec();

        tokio::task::spawn_blocking(move || -> anyhow::Result<()> {
            let write_txn = db.begin_write()?;
            {
                let mut table = write_txn.open_table(super::META_TABLE)?;
                table.insert(key_bytes.as_slice(), value.as_slice())?;
            }
            write_txn.commit()?;
            Ok(())
        })
        .await
        .map_err(|e| {
            ctx.span().add_event(
                "Task join error",
                vec![KeyValue::new("error", e.to_string())],
            );
            tonic::Status::internal(format!("Internal task error: {e}"))
        })?
        .map_err(|e| {
            ctx.span().add_event(
                "Failed to set value",
                vec![KeyValue::new("error", e.to_string())],
            );
            tonic::Status::internal(format!("Failed to set value: {e}"))
        })?;

        ctx.span()
            .add_event("Value set successfully", vec![KeyValue::new("key", key)]);
        Ok(tonic::Response::new(Empty {}))
    }

    async fn delete(
        &self,
        request: tonic::Request<meta::Key>,
    ) -> std::result::Result<tonic::Response<Empty>, tonic::Status> {
        let parent_ctx = request
            .extensions()
            .get::<Context>()
            .cloned()
            .unwrap_or_else(Context::new);
        let ctx = ctx_span!(&parent_ctx, "Meta::delete");
        defer!(ctx.span().end());

        let key = request.into_inner().key;
        let db = self.db.clone();
        let key_bytes = key.as_bytes().to_vec();

        tokio::task::spawn_blocking(move || -> anyhow::Result<()> {
            let write_txn = db.begin_write()?;
            {
                let mut table = write_txn.open_table(super::META_TABLE)?;
                table.remove(key_bytes.as_slice())?;
            }
            write_txn.commit()?;
            Ok(())
        })
        .await
        .map_err(|e| {
            ctx.span().add_event(
                "Task join error",
                vec![KeyValue::new("error", e.to_string())],
            );
            tonic::Status::internal(format!("Internal task error: {e}"))
        })?
        .map_err(|e| {
            ctx.span().add_event(
                "Failed to delete key",
                vec![KeyValue::new("error", e.to_string())],
            );
            tonic::Status::internal(format!("Failed to delete key: {e}"))
        })?;

        ctx.span()
            .add_event("Key deleted successfully", vec![KeyValue::new("key", key)]);
        Ok(tonic::Response::new(Empty {}))
    }
}
