// leading `::` = the external crate `adapter`, not the local module `sink::adapter`
use ::adapter::adapter::{Adapter, EventType, RustAdapter};
use anyhow::{Context, Result};
use profiler_core::callstack::CallStack;

mod models;
use models::models::{CallEdge, CallResult};

mod sink;
use sink::adapter;

use crate::sink::adapter::{Input, Sink};

// usage: agent <target-binary> <profiler.bpf.o> [crate-prefix] [collector-addr]
#[tokio::main]
async fn main() -> Result<()> {
    let mut args = std::env::args().skip(1);
    let binary_path = args.next().context("missing <target-binary>")?;
    let bpf_path: String = args.next().context("missing <profiler.bpf.o>")?;
    let crate_prefix = args.next().unwrap_or_else(|| "main".to_string());
    let sinker = args.next().unwrap_or_else(|| "grpc".to_string());
    let collector_addr = args.next().unwrap_or_else(|| "http://127.0.0.1:50051".to_string());

    // attach before connecting: if the probes fail there is nothing to stream
    let mut rust_adapter = RustAdapter::new(binary_path, &bpf_path, crate_prefix)?;
    rust_adapter.scan()?;
    rust_adapter.map()?;
    // convert sinker type string into a type 
    let sinker_type = adapter::parse(&sinker)?;
    // connects and starts streaming in the background; main only sees the trait
    let mut sink: Box<dyn Sink> = adapter::sinker_type(sinker_type, collector_addr).await?;
    // spawn a thread that is constantly reading the ring-buffer
    let reader = std::thread::spawn(move || -> Result<()> {
        let mut callstack = CallStack::new();
        loop {
            let data = rust_adapter.reader()?;
            // gRPC protobuf separation
            let kind: Input = match data.event_type {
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
                    // AgentEvent { kind: Some(kind) 
                    Input::CallEdge(call_edge)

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
                    Input::CallResult(call_result)
                }
            };
            // Err means the sink can't deliver anymore (e.g. collector down) -> stop reading
            sink.send(kind)?;
        }
    });

    // the streaming already runs in a tokio task (started inside the sink);
    // main just waits for the reader thread to finish
    reader.join().expect("reader thread panicked")?;
     
    Ok(())
}
