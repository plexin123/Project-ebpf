
pub struct CallEdge{
    pub trace_id : String,
    pub caller : String,
    pub callee : String,
    pub pid : u32,
    pub tid : u32,   
}

pub struct CallResult {
    pub trace_id: String,

    pub function: String,

    pub time_stamp: u64,

    pub self_time: u64,

    pub total_time: u64,

    pub pid: u32,

    pub tid: u32,
}
