# Observability checklist

How to know that Lumentrace's numbers are **complete, fresh and correct**
before trusting them, and how to detect real anomalies in the target.

The pipeline every event goes through:

```
uprobe ─▶ BPF ringbuf ─▶ agent reader ─▶ callstack ─▶ mpsc ─▶ gRPC ─▶ collector ─▶ SQLite / WebSocket ─▶ UI
  (1)        (2)            (3)            (4)         (5)      (6)       (7)             (8)           (9)
```

Each section has the checklist, where it lives in the code, and the
question you should be able to answer when it's done.

---

## 1. Funnel: count events at every stage

If you can't say how many events entered and left each stage, you can't say
where they got lost.

- [ ] **Kernel:** counter of `bpf_ringbuf_reserve` failures (a `BPF_MAP_TYPE_PERCPU_ARRAY`
      incremented in the `if(!event)` branch of `profiler.bpf.c`)
- [ ] **Agent reader:** events read from the ring buffer
- [ ] **Decode:** events that failed `parse_bytes` (needs `DecodeError` instead of `unwrap`)
- [ ] **Callstack:** orphan exits (today a silent `continue` in `agent/src/main.rs`)
- [ ] **Callstack:** frames still open when the agent stops or the thread ends
- [ ] **Channel:** times `blocking_send` waited and how long (backpressure)
- [ ] **gRPC:** events sent by the agent vs. received by `collector.StreamingData`
- [ ] **Backend:** `InsertEvent` failures (today only a `log.Printf`)
- [ ] **Backend:** WebSocket messages broadcast and clients connected
- [ ] Print the funnel at shutdown, e.g. `read 1200 → paired 1200 → sent 1200 → stored 600`

> **Question:** an event disappeared. In which of the 9 stages did it happen,
> and how do you prove it?

---

## 2. Missing events / completeness

The invariant: **every enter has exactly one exit** on the same thread.

- [ ] Golden test with `orders` (3 workers × 20 orders, every 5th invalid).
      Expected calls per run:

      | function          | expected |
      |-------------------|----------|
      | `process_batch`   | 3        |
      | `validate_order`  | 60       |
      | `find_customer`   | 60       |
      | `compute_price`   | 48       |
      | `compute_tax`     | 48       |
      | `apply_discount`  | 120 (recursion included) |
      | `save_order`      | 48       |
      | `serialize`       | 48       |
      | `checksum`        | 108 (60 from validate + 48 from save) |

- [ ] Script that runs `orders` and compares observed vs. expected counts (0 missing = pass)
- [ ] `exit()` checks that the exiting cookie matches the top frame; count mismatches
- [ ] Decide the policy on mismatch: drop the exit, or pop until the matching frame
- [ ] Calls already running when the agent attached are counted, not hidden
- [ ] Stress run (raise `ORDERS_PER_WORKER` to 10 000) and watch the kernel drop counter

> **Question:** if one exit is lost, how many wrong durations does your
> callstack produce afterwards — one, or every call above it in that thread?

---

## 3. Frequency / volume

- [ ] Events per second at each funnel stage
- [ ] Calls per second **per function** (sent to the UI, not only durations)
- [ ] Ring buffer fill level (how close to the 16 MB limit)
- [ ] Call count per edge (`caller → callee`); today `add_edge` deduplicates and loses it
- [ ] Calls per function **per commit**, stored, so a change in call count is visible
- [ ] Overhead budget: max events/s before the target slows down by more than X %

> **Question:** a regression can be "the function got slower" or "the
> function is now called 10× more". Which one does your system detect today?

---

## 4. Freshness / latency of the data

- [ ] End-to-end lag: time the UI receives an event − time the function exited
- [ ] Clock conversion: `bpf_ktime_get_ns` (since boot) → wall clock, done once in the agent
- [ ] Per-stage lag (agent → backend, backend → UI) to find the slow hop
- [ ] Heartbeat from the agent when there are no events ("alive, nothing to report"
      vs. "dead")
- [ ] "Last event seen" per process in the UI, and a stale badge after N seconds
- [ ] Process-ended signal so old processes stop looking live

> **Question:** the graph hasn't changed for 30 s. Is the target idle, the
> agent dead, or the WebSocket disconnected? Can the UI tell the difference?

---

## 5. Accuracy of the measurements

- [ ] Known-timing target: `main.rs` with `sleep(2s)` / `sleep(4s)` → measured within ±1 %
- [ ] Invariant: `self_time + Σ children total_time == total_time` for every call
- [ ] `self_time` uses `checked_sub`; count underflows instead of panicking
- [ ] Probe overhead benchmark: run `orders` with and without the agent, compare wall time
- [ ] Know the floor: functions faster than ~2× the probe cost are reported but flagged
- [ ] Wall time vs. CPU time: document that `sleep` counts as self time

> **Question:** `compute_tax` reports 3 µs. How much of that is the function
> and how much is your uprobe?

---

## 6. Anomaly detection (regressions)

Today: p95 of the last 20 total times vs. a baseline taken from the **first** sample, threshold 20 %.

- [ ] Baselines persisted per function **and commit** in SQLite, loaded at startup
- [ ] Minimum sample size before setting a baseline (not 1 call)
- [ ] Warm-up: ignore the first N calls (cold caches, page faults)
- [ ] Choose the metric: **self time** (finds the culprit) vs. total time (flags every ancestor)
- [ ] Choose the statistic: p50 for typical, p95/p99 for tail; maybe both
- [ ] Noise-aware threshold (e.g. compare against the baseline's spread, MAD or stddev),
      not a fixed 20 %
- [ ] Hysteresis: N consecutive windows over threshold before flagging, to avoid flapping
- [ ] Call-count anomaly (see section 3), not only latency
- [ ] **False-positive test:** run the same commit twice → 0 regressions
- [ ] **True-positive test:** `SLOW_LOOKUP = false` → `true` → only `find_customer` flagged

> **Question:** how do you prove a regression is real and not noise — and
> what would you show a reviewer as evidence?

---

## 7. Watching the watcher (self-observability)

- [ ] Agent CPU and memory while tracing `orders`
- [ ] Channel depth (mpsc) over time
- [ ] gRPC disconnects / reconnects
- [ ] Health endpoint or status line for agent and backend
- [ ] Clean Ctrl+C: both sides flush and print the funnel before exiting

> **Question:** if the agent itself is slow, which of your metrics shows it
> first?

---

## 8. Storage and retention

- [ ] Rows written per `orders` run (and per hour at a realistic rate)
- [ ] Retention policy (keep last N commits? last N days?)
- [ ] Index on `(function_name, commit_hash, time_stamp)` for the history query
- [ ] Self time stored, so history and live view show the same fields

> **Question:** after a month of CI runs, how big is `app.db` and how fast is
> `/history/{name}`?

---

## Suggested order

1. **Funnel counters (1)** + **golden test (2)**: without them nothing else can be trusted
2. **Persisted baselines + false/true-positive tests (6)**: the demo depends on it
3. **Freshness: heartbeat + stale badge (4)**
4. **Accuracy and overhead (5)**
5. **Frequency per edge/commit (3)**, **self-observability (7)**, **storage (8)**
