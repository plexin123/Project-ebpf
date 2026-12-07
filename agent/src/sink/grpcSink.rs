use sync::mpsc::Receiver;
use sync::mpsc::Sender;
use profiler::{AgentEvent, CallEdge, CallResult, agent_event::Kind, routing_functions_client::RoutingFunctionsClient};
use crate::adapter::Sink;
use tokio::sync::mpsc;
pub mod profiler {
    tonic::include_proto!("profiler");
}

enum Input{
    CallEdge(CallEdge),
    CallResult(profiler_core::callstack::CallStack)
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
    // Input should wrap the data 
    fn conversion (data : Input) -> Kind {
        let converted = match data{
            Input::CallEdge(enter_event)=> {
                //return 
                Kind::Edge((enter_event))
            }
            Input::CallResult(exit_event) =>{
                // return
                Kind::Result(exit_event)
            }
        };
        converted
    }
}

// implementation of the sink interface
impl Sink for GrpcSink{

    async fn new(collector_address : String) -> Self{
        let (send, rece) =  mpsc::channel::<AgentEvent>(1024);
        Self{ 
            client : RoutingFunctionsClient::connect(collector_addr.clone()).await.with_context(|| format!("could not connect to {collector_addr}"))?,
            sender : send,
            receiver : rece,
        };

        Self
    }

    fn send(&mut self, kind: Kind) -> AgentEvent{

        AgentEvent{ kind: Some(kind) }

    }

    async fn stream(&mut self) {

        self.client.streaming_data(ReceiverStream::new(rx)).await?;
        
    }
}


