use crate::grpcSink::GrpcSink;

const GRPC : String = "grpc".to_string();
pub trait Sink{
    pub fn new(collector_address : String) -> Self;
    pub fn send(&mut self, span : Span);
    pub fn stream(&mut self, span : Span);
}

pub fn sinker_type(sinker : String) -> Sink{
    let data:dyn Sink = match sinker {
            GRPC => {
                GrpcSink
        }
    };
    data
}