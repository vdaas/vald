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

use config::Config;
use std::time::Duration;

mod handler;
mod middleware;
mod qbg_service;

#[cfg(test)]
mod qbg_transport_tests;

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
        "m" => Some(Duration::from_secs(num.checked_mul(60)?)),
        "h" => Some(Duration::from_secs(num.checked_mul(3600)?)),
        _ => None,
    }
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let addr = "0.0.0.0:8081".parse()?;
    let settings = Config::builder()
        .add_source(config::File::with_name("/etc/server/config.yaml"))
        .build()?;
    let _logger =
        flexi_logger::Logger::try_with_str(settings.get::<String>("logging.level")?)?.start()?;
    let service = qbg_service::Service::open(&settings)?;
    let agent = handler::Agent::new(
        service,
        "agent-qbg",
        "127.0.0.1",
        "vald/internal/core/algorithm",
        "vald-agent",
        10,
    );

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

    let builder = builder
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
        .http2_max_header_list_size(
            settings.get::<u32>(format!("{grpc_key}.grpc.max_header_list_size").as_str())?,
        )
        .max_concurrent_streams(
            settings.get::<u32>(format!("{grpc_key}.grpc.max_concurrent_streams").as_str())?,
        )
        .layer(layer);
    let receive_size =
        settings.get::<usize>(format!("{grpc_key}.grpc.max_receive_message_size").as_str())?;
    let send_size =
        settings.get::<usize>(format!("{grpc_key}.grpc.max_send_message_size").as_str())?;
    handler::with_agent_services!(builder, agent, receive_size, send_size)
        .serve(addr)
        .await?;

    Ok(())
}
