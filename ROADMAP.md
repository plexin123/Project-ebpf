# Roadmap

Lumentrace answers one question:

> **Did this commit make my code slower, and where?**

Everything here serves that question. Each item is a **lego**: one block with a
fixed responsibility, a clear input and output, and something it is **not**
allowed to do. A lego can be replaced without touching its neighbours.

## The pattern

An event pipeline in stages (pipes and filters over an event stream, the same
shape as Twitch's QoUX pipeline). Data moves up one level at every stage:

| Level | What it is | Example |
|---|---|---|
| **Event** | Something that happened. Raw, immutable | `find_customer` took 7 ms |
| **Metric** | Events grouped by key and window | `find_customer` @ commit B: count 60, p95 7 ms |
| **Signal** | A metric compared against its baseline | `find_customer` +250 %, culprit |
| **Action** | What a human or a machine does with it | UI, CLI exit code |

```
AGENT                                   BACKEND
Probe → Source → Core → Sink ═gRPC═▶ Ingest ─▶ Aggregator ─▶ Detector
                                       │           │            │
                                    events      metrics      signals     (SQLite)
                                                                 │
                                                  API ◀──────────┘
                                                ┌──┴──┐
                                               UI    CLI
```

Rules:
1. Each stage does one thing and does not know who comes before or after.
2. Stages are connected by queues (channels, gRPC).
3. Events are immutable; stages derive new data.
4. Everything derived can be recomputed from the stored events.
5. Alerts look at metrics, never at a single event.

Difficulty: ⭐ an afternoon · ⭐⭐ a few days · ⭐⭐⭐ a week · ⭐⭐⭐⭐ research needed · ⭐⭐⭐⭐⭐ the deep end

Decisions already made: [ADR-001] regression detection lives in the backend;
[ADR-002] the agent sends raw spans, not aggregates.

---

## 0. Foundation: refine what exists

| Lego | What you do | ⭐ | Question to think about |
|---|---|---|---|
| **Cleanup** | Untrack `node_modules`, delete `backend/callstack` and the empty dirs, merge `documentation.md` into the README, one language for code and comments | ⭐ | What does a stranger conclude about the project in the first 30 s of opening the repo? |
| **Contract** | `profiler.proto` is the only definition of the wire types; no hand-written copies | ⭐⭐ | Should the type stored in the DB be the same type that travels over the network? |
| **Domain types** | `Span` in `profiler-core`; proto types only exist at the edges | ⭐⭐ | Which crate is allowed to know that gRPC exists? |
| **Config** | Flags or env for ports, DB path and URLs (`VITE_BACKEND_URL`); a real CLI for the agent (`--target --prefix --sink`) | ⭐ | Which settings change between your laptop, the VM and CI — and which never change? |
| **Errors** | `DecodeError` instead of `unwrap`; cookie check and `checked_sub` in `exit()` | ⭐⭐ | When a single event is broken, should the agent stop, skip it, or resynchronise? |
| **One command** | `Makefile`: `make bpf`, `make backend`, `make agent`, `make demo` | ⭐ | Can someone run the demo without reading the README? |
| **Clean shutdown** | Ctrl+C: the agent flushes the sink, the backend closes the run | ⭐⭐ | What happens to the spans still sitting in the channel when you press Ctrl+C? |

## 1. v0.1 — Commit diff

| # | Lego | What you do | ⭐ | Question to think about |
|---|---|---|---|---|
| 1 | **Sink** (agent) | `trait Sink` + `GrpcSink` + `StdoutSink`. The reader loop only knows `Span` | ⭐⭐ | One span at a time or a batch? Who decides on a retry: the sink or the caller? Do you need `flush()`? |
| 2 | **Run** (new concept) | Each execution is an entity: `run_id, commit, target, start, end`. Spans belong to a run | ⭐⭐ | Who creates a run and how does the backend know it ended if the agent dies? Three runs of the same commit: three runs or one? |
| 3 | **Ingest / Aggregator / Detector** (backend) | Split `collector.go` into three stages connected by channels; Aggregator and Detector are pure functions | ⭐⭐⭐ | Window by count, by time, or by run? What changes for a server that never exits? |
| 4 | **Store** | Tables `runs`, `events`, `metrics`, `signals`; baselines survive a restart; `Store` interface + in-memory version for tests | ⭐⭐ | What is the baseline for commit B: the previous commit, the last N commits, or `main`? |
| 5 | **API `/compare?a=&b=`** | Per function: count, p50, p95 for A and B, delta, verdict | ⭐⭐ | How do you sort the result? What does the API return for a function that only exists in B? |
| 6 | **Compare view** (UI) | Pick two commits → table sorted by worst delta → the same CallGraph coloured by delta | ⭐⭐ | How do you show "faster" without it looking like an error? Colour-blind users? |
| 7 | **CLI for CI** | `lumentrace compare A B --fail-on 20%` → exit code 1 on regression | ⭐⭐ | What should CI do when there is no baseline yet: pass, fail, or warn? |

## 2. v0.2 — From "something is slower" to "this is why"

| Lego | What you do | ⭐ | Question to think about |
|---|---|---|---|
| **Call-count delta** | `metrics` stores count per function and per edge; compare shows "called 10× more" | ⭐⭐ | Slower function or the same function called more often: which one is worse, and how do you show both? |
| **Blame** | Walk the graph and point at the function whose **self** time changed, not every ancestor | ⭐⭐⭐ | `validate` +5 ms total, `find_customer` +5 ms self. What rule picks `find_customer`? What if a child is now called more times but none got slower? |
| **Significance** | Replace the fixed 20 % with Mann-Whitney U or a bootstrap confidence interval | ⭐⭐⭐ | How many samples do you need before you can say anything? What do you show while you don't have them? |
| **Noise budget** | Run the same commit N times, measure natural variation per function, use it as the threshold | ⭐⭐ | Why can the same function be noisier on the VM than on bare metal? |
| **Mergeable histograms** | Log-bucket histogram in the Aggregator; p50/p95/p99 from buckets | ⭐⭐⭐ | Why can two histograms be merged but two p95s cannot? What error do the buckets introduce? |
| **Funnels (QoUX)** | Conversion per step (`validate → price → save`) per commit; alert on drops | ⭐⭐⭐ | How do you know a call *failed*? What does the uretprobe see when the function returns? |
| **FileSink + replay** | Record a real run to a file; replay it into Core and the backend on your Mac | ⭐⭐ | What happens if the file is cut in half by a crash? How do you detect it? |
| **History chart** | Latency over time, baseline band, commit markers | ⭐⭐ | What should one point on the chart be: one span, one window, or one run? |

## 3. v0.3 — Deeper eBPF

| Lego | What you do | ⭐ | Question to think about |
|---|---|---|---|
| **Process lifecycle** | `sched_process_exec` / `exit` tracepoints; the backend knows when a process ended; stale badge in the UI | ⭐⭐⭐ | Is "no events for 30 s" an idle process, a dead process, or a dead agent? |
| **Attach to a live PID** | Profile something already running (a server) | ⭐⭐⭐ | What do you do with calls that were already in flight when you attached? |
| **On-CPU vs off-CPU** | `sched_switch` tracepoint; split each call into running vs waiting | ⭐⭐⭐⭐ | Your `sleep(2s)` reports 2 s of self time. Is that a lie? What should the UI call it? |
| **Cross-thread edges** | Propagate the trace through `clone()` so `main → worker` appears | ⭐⭐⭐⭐ | Is a thread spawn a "call"? How would you draw it differently? |
| **Overhead budget** | Detect hot tiny functions and detach them automatically; show it in the UI | ⭐⭐⭐⭐ | How do you measure your own cost without your measurement changing it? |
| **Standard exports** | Speedscope / pprof / OpenTelemetry as another Sink or endpoint | ⭐⭐ | Which of your concepts don't exist in their format, and what do you lose? |
| **Async / Go targets** | Task-aware stacks instead of thread-aware | ⭐⭐⭐⭐⭐ | What is "the stack" when a function can pause and resume on another thread? |

---

## Suggested order

**Foundation (cleanup, config, contract) → v0.1 in order 1–7 → call counts → Blame
→ Significance → history chart → Process lifecycle → On/off-CPU.**

Write a short ADR every time you pick between two options. The question in each
row is the starting point for that ADR.
