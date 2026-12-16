use super::grpcSink::GrpcSink;
use crate::models::models::{CallEdge, CallResult};
use anyhow::Result;
// use crate::fileSink::FileSink;

// agnostic event: what every sink receives (no protobuf here)
pub enum Input {
    CallEdge(CallEdge),
    CallResult(CallResult),
}

pub enum SinkKind {
    Grpc,
}

// the contract: only what an already-built sink can do.
// - no `new`: each sink is built differently (that is the factory's job)
// - no `async`: send() is called from the reader std::thread, which can't .await
// - both rules keep it usable as Box<dyn Sink>
// - `Send`: lets us move the Box<dyn Sink> into the reader thread
pub trait Sink: Send {
    fn send(&mut self, event: Input) -> Result<()>;
}

// string -> description (fails early on a bad name)
pub fn parse(s: &str) -> Result<SinkKind> {
    match s {
        "grpc" => Ok(SinkKind::Grpc),
        other => anyhow::bail!("unknown sink: {other}"),
    }
}

// factory: description -> agnostic sink, already connected and running
pub async fn sinker_type(kind: SinkKind, addr: String) -> Result<Box<dyn Sink>> {
    match kind {
        SinkKind::Grpc => Ok(Box::new(GrpcSink::connect(addr).await?)),
    }
}
