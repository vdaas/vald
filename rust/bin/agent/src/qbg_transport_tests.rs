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

use super::{handler, qbg_service};
use anyhow::{Context, Result};
use proto::{
    core::v1::agent_client::AgentClient,
    payload::v1::{Empty, control, flush, insert, object, remove, search, upsert},
    vald::v1::{
        flush_client::FlushClient, index_client::IndexClient, insert_client::InsertClient,
        object_client::ObjectClient, remove_client::RemoveClient, search_client::SearchClient,
        upsert_client::UpsertClient,
    },
};
use tokio::{net::TcpListener, sync::oneshot, task::JoinHandle};
use tokio_stream::wrappers::TcpListenerStream;
use tonic::{
    Code,
    transport::{Channel, Server},
};

type Shutdown = (
    oneshot::Sender<()>,
    JoinHandle<Result<(), tonic::transport::Error>>,
);
const DIM: usize = 128;

fn settings(path: &std::path::Path, dimension: usize) -> Result<config::Config> {
    Ok(config::Config::builder()
        .set_override("qbg.index_path", path.to_str().context("UTF-8 test path")?)?
        .set_override("qbg.dimension", dimension as i64)?
        .set_override("qbg.number_of_subvectors", 64)?
        .set_override("qbg.number_of_objects", 500)?
        .build()?)
}

async fn start(settings: &config::Config) -> Result<(Channel, Shutdown)> {
    let listener = TcpListener::bind(("127.0.0.1", 0)).await?;
    let address = listener.local_addr()?;
    let (stop, stopped) = oneshot::channel();
    let service = qbg_service::Service::open(settings)?;
    let agent = handler::Agent::new(service, "agent-qbg", "127.0.0.1", "qbg", "agent", 4);
    let router = handler::with_agent_services!(Server::builder(), agent, 1_048_576, 1_048_576);
    let task = tokio::spawn(
        router.serve_with_incoming_shutdown(TcpListenerStream::new(listener), async move {
            drop(stopped.await)
        }),
    );
    let channel = Channel::from_shared(format!("http://{address}"))?
        .timeout(std::time::Duration::from_secs(90))
        .connect()
        .await?;
    Ok((channel, (stop, task)))
}

async fn stop((stop, task): Shutdown) -> Result<()> {
    stop.send(()).ok().context("agent stopped too soon")?;
    task.await??;
    Ok(())
}

fn object_request(id: &str) -> object::VectorRequest {
    object::VectorRequest {
        id: Some(object::Id { id: id.to_owned() }),
        ..Default::default()
    }
}

fn vector(id: &str, offset: usize) -> object::Vector {
    object::Vector {
        id: id.to_owned(),
        vector: (0..DIM).map(|i| (i + offset) as f32).collect(),
        timestamp: 0,
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn qbg_roundtrip_through_grpc() -> Result<()> {
    let dir = tempfile::tempdir()?;
    let config = settings(dir.path(), DIM)?;
    let (channel, shutdown) = start(&config).await?;
    let mut insert = InsertClient::new(channel.clone());
    let mut get = ObjectClient::new(channel.clone());
    let mut find = SearchClient::new(channel.clone());
    let mut index = IndexClient::new(channel.clone());
    let mut build = AgentClient::new(channel.clone());
    let mut flush = FlushClient::new(channel.clone());
    let mut remove = RemoveClient::new(channel.clone());
    let mut upsert = UpsertClient::new(channel);

    let original = vector("doc-000", 0);
    insert
        .insert(insert::Request {
            vector: Some(original.clone()),
            config: Some(insert::Config {
                timestamp: 100,
                ..Default::default()
            }),
        })
        .await?;
    let pending = index.index_info(Empty {}).await?.into_inner();
    assert_eq!((pending.stored, pending.uncommitted), (0, 1));
    assert_eq!(flush.flush(flush::Request {}).await?.into_inner().stored, 1);
    let exact = find
        .search(search::Request {
            vector: original.vector.clone(),
            config: Some(search::Config {
                num: 1,
                radius: -1.0,
                ..Default::default()
            }),
        })
        .await?
        .into_inner();
    assert_eq!(exact.results[0].id, original.id);
    assert_eq!(exact.results[0].distance, 0.0);

    for n in 1..100 {
        insert
            .insert(insert::Request {
                vector: Some(vector(&format!("doc-{n:03}"), n)),
                config: Some(insert::Config {
                    timestamp: 100,
                    ..Default::default()
                }),
            })
            .await?;
    }
    let pending = index.index_info(Empty {}).await?.into_inner();
    assert_eq!((pending.stored, pending.uncommitted), (1, 99));
    let invalid = upsert
        .upsert(upsert::Request {
            vector: Some(object::Vector {
                vector: vec![f32::NAN; DIM],
                ..original.clone()
            }),
            config: Some(upsert::Config::default()),
        })
        .await
        .expect_err("non-finite vectors must not cross the FFI");
    assert_eq!(invalid.code(), Code::InvalidArgument);

    let request = search::Request {
        vector: original.vector.clone(),
        config: Some(search::Config {
            num: 10,
            epsilon: 0.1,
            radius: -1.0,
            ..Default::default()
        }),
    };
    let stored = flush.flush(flush::Request {}).await?.into_inner();
    assert_eq!((stored.stored, stored.uncommitted), (100, 0));
    let outcome = find.search(request.clone()).await?.into_inner();
    assert!(!outcome.results.is_empty());
    assert!(
        outcome
            .results
            .iter()
            .all(|result| result.id.starts_with("doc-"))
    );

    remove
        .remove(remove::Request {
            id: Some(object::Id {
                id: "doc-000".into(),
            }),
            config: Some(remove::Config {
                timestamp: 99,
                ..Default::default()
            }),
        })
        .await?;
    assert_eq!(
        get.get_object(object_request("doc-000"))
            .await?
            .into_inner()
            .timestamp,
        100
    );

    // See the new generation in-process, but a restart without SaveIndex must recover the last Flush.
    let replacement = vector("doc-000", 150);
    upsert
        .upsert(upsert::Request {
            vector: Some(replacement.clone()),
            config: Some(upsert::Config {
                timestamp: 200,
                ..Default::default()
            }),
        })
        .await?;
    build
        .create_index(control::CreateIndexRequest::default())
        .await?;
    let current = get
        .get_object(object_request("doc-000"))
        .await?
        .into_inner();
    assert_eq!(
        (current.vector, current.timestamp),
        (replacement.vector, 200)
    );
    stop(shutdown).await?;

    let (channel, shutdown) = start(&config).await?;
    let mut get = ObjectClient::new(channel.clone());
    let mut remove = RemoveClient::new(channel.clone());
    let mut find = SearchClient::new(channel.clone());
    let mut flush = FlushClient::new(channel);
    let restored = get
        .get_object(object_request("doc-000"))
        .await?
        .into_inner();
    assert_eq!(
        (restored.vector, restored.timestamp),
        (original.vector, 100)
    );
    remove
        .remove(remove::Request {
            id: Some(object::Id {
                id: "doc-000".into(),
            }),
            config: Some(remove::Config {
                timestamp: 300,
                ..Default::default()
            }),
        })
        .await?;
    assert_eq!(
        flush.flush(flush::Request {}).await?.into_inner().stored,
        99
    );
    assert_eq!(
        get.get_object(object_request("doc-000"))
            .await
            .unwrap_err()
            .code(),
        Code::NotFound
    );
    assert!(
        find.search(request)
            .await?
            .into_inner()
            .results
            .iter()
            .all(|result| result.id != "doc-000")
    );
    stop(shutdown).await?;
    Ok(())
}

#[test]
fn qbg_refuses_existing_index_without_uuid_manifest() -> Result<()> {
    let dir = tempfile::tempdir()?;
    std::fs::write(dir.path().join("legacy-index"), b"not owned by this Agent")?;
    let config = settings(dir.path(), DIM)?;
    assert!(qbg_service::Service::open(&config).is_err());
    assert_eq!(
        std::fs::read(dir.path().join("legacy-index"))?,
        b"not owned by this Agent"
    );
    Ok(())
}
