use std::io::Sink;

use adapter::adapter::{Adapter, EventType, RustAdapter};
use anyhow::{Context, Result};
use profiler::{AgentEvent, CallEdge, CallResult, agent_event::Kind, routing_functions_client::RoutingFunctionsClient};
use profiler_core::callstack::CallStack;

mod models;
use models::models::{CallEdge,CallResult};


use tokio::sync::mpsc;
use tokio_stream::wrappers::ReceiverStream;

mod sink;
use sink::grpcSink;
use sink::adapter;

pub mod profiler {
    tonic::include_proto!("profiler");
}

// usage: agent <target-binary> <profiler.bpf.o> [crate-prefix] [collector-addr]
#[tokio::main]
async fn main() -> Result<()> {
    let mut args = std::env::args().skip(1);
    let binary_path = args.next().context("missing <target-binary>")?;
    let bpf_path: String = args.next().context("missing <profiler.bpf.o>")?;
    let crate_prefix = args.next().unwrap_or_else(|| "main".to_string());
    let sinker = args.next().unwrap_or_else(|| "grpc"());
    let collector_addr = args.next().unwrap_or_else(|| "http://127.0.0.1:50051".to_string());

    // attach before connecting: if the probes fail there is nothing to stream
    let mut rust_adapter = RustAdapter::new(binary_path, &bpf_path, crate_prefix)?;
    rust_adapter.scan()?;
    rust_adapter.map()?;
    // convert sinker type string into a type 
    let sinker_type = adapter::parse(&sinker.to_string());
    let mut sink = sink::adapter::sinker_type(kind, addr);
    // connect to gRPC server
    let mut client: RoutingFunctionsClient<tonic::transport::Channel> = RoutingFunctionsClient::connect(collector_addr.clone())
        .await
        .with_context(|| format!("could not connect to {collector_addr}"))?;

    // reader() blocks on poll(), so it gets its own OS thread instead of a tokio task
    let (tx, rx) = mpsc::channel::<AgentEvent>(1024);
    // spawn a thread that is constantly reading the ring-buffer
    let reader = std::thread::spawn(move || -> Result<()> {
        let mut callstack = CallStack::new();
        loop {
            let data = rust_adapter.reader()?;
            // gRPC protobuf separation
            let kind  = match data.event_type {
                EventType::Enter => {
                    // calling the stack enter
                    let edge: profiler_core::callstack::CallEvent = callstack.enter(data.unique_identifier, data.func_name, data.time_stamp);
                    // take general values and convert them into specific one required to the protocol in this case grpc requires protobuf
                    let call_edge = CallEdge{
                        trace_id: edge.trace_id,
                        caller: edge.caller,
                        callee: edge.callee,
                        pid: data.process_id,
                        tid: data.thread_id,
                    };
                    grpcSink::conversion(Input::CallEdge(call_edge))
                    
                    // grpsSink.indentifier(edge, data) -> Kind:
                    // if data event type == 
                }
                EventType::Exit => {
                    // no matching enter: the function was already running when we attached
                    let Some(result) = callstack.exit(data.unique_identifier, data.time_stamp) else {
                        continue;
                    };
                    let call_result = CallResult{
                        trace_id: result.trace_id,
                        function: result.function,
                        time_stamp: data.time_stamp,
                        self_time: result.self_time,
                        total_time: result.total_time,
                        pid: data.process_id,
                        tid: data.thread_id,
                    };
                    grpcSink::conversion(Input::CallEdge(CallEdge))
                }
            };
            // Err means the gRPC side dropped the receiver -> stop reading
            if tx.blocking_send(AgentEvent { kind: Some(kind) }).is_err() {
                return Ok(());
            }
        }
    });

    // keeps main alive for as long as the stream is open
    // the actual send function from the client  
    client.streaming_data(ReceiverStream::new(rx)).await?;

    reader.join().expect("reader thread panicked")?;
    Ok(())
}
