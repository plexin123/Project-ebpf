use anyhow::{Context, Result};
use tokio::sync::mpsc::{self, Sender};
use tokio_stream::wrappers::ReceiverStream;

use super::adapter::{Input, Sink};

// protobuf types are private: only this file knows gRPC exists
mod profiler {
    tonic::include_proto!("profiler");
}
use profiler::{AgentEvent, agent_event::Kind, routing_functions_client::RoutingFunctionsClient};

pub struct GrpcSink {
    // the only thing send() needs; the receiver lives inside the streaming task
    sender: Sender<AgentEvent>,
}

impl GrpcSink {
    // connect + start streaming in the background for the whole session
    pub async fn connect(collector_address: String) -> Result<Self> {
        let mut client = RoutingFunctionsClient::connect(collector_address.clone())
            .await
            .with_context(|| format!("could not connect to {collector_address}"))?;

        // bridge: reader std::thread (sync) -> channel -> tokio task (async)
        let (sender, receiver) = mpsc::channel::<AgentEvent>(1024);

        // the receiver and the client move into this task; it ends when the
        // channel closes (sink dropped) or the collector fails
        tokio::spawn(async move {
            if let Err(e) = client.streaming_data(ReceiverStream::new(receiver)).await {
                eprintln!("grpc stream ended with error: {e}");
            }
        });

        Ok(Self { sender })
    }

    // agnostic Input -> protobuf AgentEvent (field by field)
    fn conversion(data: Input) -> AgentEvent {
        let kind = match data {
            Input::CallEdge(e) => Kind::Edge(profiler::CallEdge {
                trace_id: e.trace_id,
                caller: e.caller,
                callee: e.callee,
                pid: e.pid,
                tid: e.tid,
            }),
            Input::CallResult(r) => Kind::Result(profiler::CallResult {
                trace_id: r.trace_id,
                function: r.function,
                time_stamp: r.time_stamp,
                self_time: r.self_time,
                total_time: r.total_time,
                pid: r.pid,
                tid: r.tid,
            }),
        };
        AgentEvent { kind: Some(kind) }
    }
}

impl Sink for GrpcSink {
    fn send(&mut self, event: Input) -> Result<()> {
        let msg = Self::conversion(event);
        // blocking_send: we are in the reader std::thread, not inside tokio.
        // Err = the streaming task ended (collector down) and dropped the receiver
        self.sender
            .blocking_send(msg)
            .map_err(|_| anyhow::anyhow!("grpc stream closed"))
    }
}
