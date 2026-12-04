use sync::mpsc::Receiver;
use sync::mpsc::Sender;
use profiler::{AgentEvent, CallEdge, CallResult, agent_event::Kind, routing_functions_client::RoutingFunctionsClient};
use crate::adapter::Sink;
use tokio::sync::mpsc;
pub mod profiler {
    tonic::include_proto!("profiler");
}

pub struct GrpcSink {
   
    // client gRPC
    client : RoutingFunctionsClient<tonic::transport::Channel>,
    // sender/receiver channel
    sender : Sender<AgentEvent>,
    receiver : Receiver<AgentEvent>
}

// initializer
impl GrpcSink {
    async fn new(collector_address : String) -> Self{
        let (send, rece) =  mpsc::channel::<AgentEvent>(1024);
        Self{ 
            client : RoutingFunctionsClient::connect(collector_addr.clone()).await.with_context(|| format!("could not connect to {collector_addr}"))?,
            sender : send,
            receiver : rece,
        };

        Self
    }
}

// implementation of the sink interface
impl Sink for GrpcSink{

    fn receive(&mut self, span : Span) {
    
    }

    async fn send(&mut self) {

        self.client.streaming_data(ReceiverStream::new(rx)).await?;
        
    }
}


