package collector

import (
	"context"
	"ebpf-project/backend/broadcast"
	"ebpf-project/backend/callstack"
	"ebpf-project/backend/database"
	"ebpf-project/backend/metrics"
	pb "ebpf-project/backend/pb"
	"errors"
	"io"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/emptypb"
)

type FunctionStats struct {
	FunctionName string
	Window       []uint64
	baselineflag bool
	baselinep95  uint64
}

// what is send to the Frontend structure
type FunctionEvent struct {
	FuncName   string  `json:"funcName"`
	Duration   uint64  `json:"duration"`
	SelfTime   uint64  `json:"selfTime"`
	Status     Status  `json:"status"`
	Baseline   uint64  `json:"baseline"`
	Current    uint64  `json:"current"`
	DriftPct   float64 `json:"driftPct"`
	TimeStamp  int64   `json:"timestamp"`
	CommitHash string  `json:"commithash"`
}

type Status string

const (
	StatusOk          Status = "ok"
	StatusBaselineSet Status = "baseline_set"
	StatusRegression  Status = "regression"
)

// gRPC server: receives the events already paired by the agent (enter/exit, self time)
// and only does the calculations, the storage and the broadcast
type Server struct {
	pb.UnimplementedRoutingFunctionsServer
	db         *database.Database
	connection *broadcast.ConnectionStructure
	commit     string
	// every agent stream runs in its own goroutine, functions is shared between them
	mu        sync.Mutex
	functions map[string]*FunctionStats
	metrics   Metrics
	// alerts    Alerts
}

func NewServer(db *database.Database, connection *broadcast.ConnectionStructure, commit string, metric Metrics) *Server {
	return &Server{
		db:         db,
		connection: connection,
		commit:     commit,
		functions:  make(map[string]*FunctionStats),
		metrics:    metric,
	}
}

func (s *Server) StreamingData(stream pb.RoutingFunctions_StreamingDataServer) error {
	for {
		event, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			// the agent closed the stream
			return stream.SendAndClose(&emptypb.Empty{})
		}
		if err != nil {
			return err
		}
		switch kind := event.Kind.(type) {
		case *pb.AgentEvent_Edge:
			s.handleEdge(kind.Edge)
		case *pb.AgentEvent_Result:
			s.handleResult(kind.Result)
		}
	}
}

func (s *Server) handleEdge(edge *pb.CallEdge) {
	// root of the stack: there is no caller, so no connection to draw
	if edge.Caller == "" {
		return
	}
	callEvent := callstack.CallEvent{Caller: edge.Caller, Callee: edge.Callee}
	s.connection.Broadcast(broadcast.WsMessage{Type: "connection", Payload: callEvent, TraceId: edge.TraceId, Pid: edge.Pid, Tid: edge.Tid})
}

type Metrics interface {
	Add(e metrics.Event)
	P50(function string) uint64
	P95(function string) uint64
	Count(function string) uint64
	SelfTotal(function string) uint64
	TopBySelf(n int) []string
	Prune(time time.Time) uint64
	Snapshot(time time.Time) metrics.Snapshot
}

// type Alerts interface {
// 	CheckBaseline(function string, p90s uint64) Result
// 	CheckBottleneck(function string, shares []Share) Result
// }

func (s *Server) handleResult(result *pb.CallResult) {

	s.mu.Lock()

	defer s.mu.Unlock()

	event := metrics.Event{
		FunctionName: result.Function,
		TotalTime:    result.TotalTime,
		SelfTime:     result.SelfTime,
		// backend clock (decision v1). Taken INSIDE the lock so every list stays
		// sorted by time: Prune's binary search depends on it.
		// result.TimeStamp is the agent clock (ns since boot): not used yet.
		TimeStamp: time.Now(),
	}
	// add
	s.metrics.Add(event)
}

// Run is the tick: every second it drops the expired events, takes a snapshot of the
// window and sends it to the frontend. It lives here (not in main) because collector
// owns s.mu, the same lock the StreamingData goroutines use for Add.
// Start it with `go server.Run(ctx)`; it returns when ctx is cancelled.
func (s *Server) Run(ctx context.Context) {
	// the "sleep": wakes the loop once per second instead of spinning at 100% CPU
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case now := <-ticker.C:
			// under the lock: only compute. Prune and Snapshot share the same "now".
			// Explicit Unlock, not defer: a defer inside a loop only runs when Run
			// returns, so the second tick (and every Add) would block forever.
			s.mu.Lock()
			s.metrics.Prune(now)
			snap := s.metrics.Snapshot(now)
			s.mu.Unlock()

			// outside the lock: I/O. A slow WebSocket client must not block Add.
			// snap is a copy, so nobody can change it while it is being sent.
			s.connection.Broadcast(broadcast.WsMessage{Type: "snapshot", Payload: snap})

		case <-ctx.Done():
			return
		}
	}
}

/*
	Aggregator
	every second we prune and take a snapshot and send as websockets
*/

// 	s.mu.Lock()
// 	defer s.mu.Unlock()

// 	funcName := result.Function
// 	if s.functions[funcName] == nil {
// 		s.functions[funcName] = &FunctionStats{FunctionName: funcName}
// 	}
// 	functionStats := s.functions[funcName]
// 	new_window := append(functionStats.Window, result.TotalTime)
// 	validated_window := stats.ValidateWindow(new_window)
// 	if len(validated_window) < 1 {
// 		return
// 	}

// 	currentbaselinep95 := stats.P95(validated_window)
// 	baselinep95 := functionStats.baselinep95

// 	event_data := FunctionEvent{
// 		FuncName: funcName,
// 		Duration: result.TotalTime,
// 		Current:  currentbaselinep95,
// 		SelfTime: result.
// 	}
// 	// FunctionEvent

// 	if functionStats.baselineflag == false {
// 		functionStats.baselinep95 = currentbaselinep95
// 		functionStats.baselineflag = true
// 		event_data.Status = StatusBaselineSet
// 		event_data.Baseline = currentbaselinep95
// 	} else {
// 		// float64 before subtracting: with uint64, current < baseline wraps around to a huge drift
// 		drift := 0.0
// 		if baselinep95 != 0 {
// 			drift = (float64(currentbaselinep95) - float64(baselinep95)) / float64(baselinep95)
// 		}
// 		event_data.Baseline = baselinep95
// 		event_data.DriftPct = drift * 100
// 		if drift > 0.2 {
// 			event_data.Status = StatusRegression
// 		} else {
// 			event_data.Status = StatusOk
// 		}
// 	}
// 	functionStats.Window = validated_window

// 	// wall clock: the agent time_stamp is bpf_ktime_get_ns (time since boot)
// 	timeStamp := time.Now()
// 	timeStampUnix := timeStamp.UnixMilli()
// 	if _, err := s.db.InsertEvent(database.FunctionEvent{
// 		FuncName:   event_data.FuncName,
// 		Duration:   event_data.Duration,
// 		Status:     database.Status(event_data.Status),
// 		Baseline:   event_data.Baseline,
// 		Current:    event_data.Current,
// 		DriftPct:   event_data.DriftPct,
// 		TimeStamp:  timeStampUnix,
// 		CommitHash: s.commit,
// 	}); err != nil {
// 		log.Printf("failed to insert event for %s: %v", funcName, err)
// 	}

// 	event_data.TimeStamp = timeStampUnix
// 	event_data.CommitHash = s.commit
// 	s.connection.Broadcast(broadcast.WsMessage{Type: "event", Payload: event_data, TraceId: result.TraceId, Pid: result.Pid, Tid: result.Tid})
// }
