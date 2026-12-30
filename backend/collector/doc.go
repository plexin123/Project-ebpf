// Package collector is the entry point of the backend. It receives the
// function calls the agent measured and turns each one into something the
// dashboard can show.
//
// # Why it exists
//
// The agent only measures: it knows how long a call took, but not whether
// that is slow. Deciding "slow" needs history (the recent values and what is
// normal for each function), and that history lives here, in one place,
// shared by every agent connected to the backend.
//
// # Where it sits
//
//	target program
//	     │ uprobes (enter / exit of each function)
//	     ▼
//	agent (Rust) ── pairs enter/exit, computes total and self time
//	     │ gRPC stream (:50051)
//	     ▼
//	collector ──┬──► SQLite     (history, read by /history/{name})
//	            └──► WebSocket  (live dashboard, :8080)
//
// # What comes in
//
// The agent sends one stream of AgentEvent messages. Each message is one of:
//
//   - CallResult: one finished call of one function. Fields: function name,
//     total time (the whole call, children included), self time (only its
//     own code, children excluded), trace id, pid, tid.
//   - CallEdge: "caller called callee". Used only to draw the call graph.
//
// # What it does with each message
//
// For a CallResult:
//
//  1. Receive – read the next event from the agent's gRPC stream.
//  2. Measure – add the call's total time to the function's recent window
//     (the last 20 calls) and compute its p95: the value 95% of those calls
//     did not exceed, i.e. how slow the bad case is.
//  3. Judge   – compare that p95 with the function's baseline, its "normal".
//     The first p95 ever computed becomes the baseline. After that, more than
//     20% slower than the baseline means a regression.
//  4. Save    – store the result in SQLite, tagged with the commit hash.
//  5. Send    – push it to the dashboard over WebSocket.
//
// For a CallEdge: skip steps 2–4 and forward it as-is (WebSocket message type
// "connection"). Edges without a caller are the root of a stack and are
// dropped, because there is no line to draw.
//
// # What goes out
//
// Every result carries a Status:
//
//   - baseline_set: first measurement of this function; it is now the normal.
//   - ok:           within 20% of the baseline.
//   - regression:   more than 20% slower than the baseline.
//
// Along with: duration, self time, current p95, baseline p95, drift
// percentage, timestamp, and commit hash. The WebSocket message type is
// "event".
//
// # Things to know
//
//   - Commit: the backend handles one commit per run. It is the first
//     command-line argument, so comparing commits means running it twice.
//   - Concurrency: every agent stream runs in its own goroutine. They share
//     the per-function history, protected by one mutex.
//   - Time: the timestamp is the backend's clock when the event is processed,
//     not when the call happened. The agent's clock (bpf_ktime_get_ns) counts
//     from machine boot, so it cannot be shown as a date directly.
//
// # Known limitations
//
//   - The baseline is set from the very first value, before there is enough
//     data to know what "normal" is.
//   - The baseline lives in memory: restarting the backend forgets it.
//   - With a window of 20 values, the p95 is the largest value in the window,
//     so one unusual call moves it.
//   - Regressions use total time, so when a child gets slower, all of its
//     callers are flagged too. Self time would point at the real culprit.
//   - A regression is sent again for every new call, not once when it starts.
//   - Saving to SQLite and sending over WebSocket happen while the mutex is
//     held, so one slow dashboard client slows down processing for every
//     function.
//
// # Planned
//
// Steps 2 and 3 move to the metrics (measure) and alerts (judge) packages.
// This package will then only receive, connect the stages, and send.
package collector
