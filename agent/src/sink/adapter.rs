use tonic::Code::Ok;

use crate::{grpcSink::GrpcSink, models::models::{CallEdge, CallResult}};
// use crate::fileSink::FileSink;
pub enum Event{
    Edge(CallEdge),
    Result(CallResult),
}

pub enum SinkKind{
    Grpc,

}

pub trait Sink{
    async fn new(collector_address : String);
    pub fn send(&mut self, span : Span);
    pub fn stream(&mut self);

}

pub fn parse(s : &str) -> anyhow::Result<Self>{
    match s {
        "grpc" => Ok(SinkKind::Grpc),
        other => anyhow::bail!("unknown sink")
    }
}



pub async fn sinker_type(kind : SinkKind, addr : Option<String>) -> Sink{
        match kind {
            SinkKind::Grpc => {
                Ok(Box::new(GrpcSink::new(addr.unwrap())))
        }
    };
    data
}