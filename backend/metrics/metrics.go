package metrics

import (
	"sort"
	"time"
)

// define the structures that is gonna be used in metrics

type Event struct {
	// Name of the function
	FunctionName string
	// total_time -> time of each function including the children
	TotalTime uint64
	// self_time -> time of each function without the children time
	SelfTime uint64
	// when the backend received the event (backend clock, set by collector with time.Now())
	TimeStamp time.Time
}

// define the functions that metrics is going to use

type MetricSystem struct {
	// hashmap window for p95 or p99 or p50 per functionName
	window map[string][]Event
	// how far back the window reaches, e.g. 10 * time.Second
	windowSize time.Duration
}

// initialize the Metric System

func NewMetricSystem(windowSize time.Duration) *MetricSystem {
	return &MetricSystem{

		window:     make(map[string][]Event),
		windowSize: windowSize,
	}
}

// define the functions of the metric System

func (m *MetricSystem) Add(metric Event) {

	// add in the hashmap

	m.window[metric.FunctionName] = append(m.window[metric.FunctionName], metric)

}

// looking for the tail in a specific window

func (m *MetricSystem) P50(name string) uint64 {

	source := m.window[name]

	events := make([]Event, len(source))

	copy(events, source)

	sort.Slice(events, func(i, j int) bool {
		return events[i].SelfTime < events[j].SelfTime
	})

	if len(events) == 0 {
		return 0
	}

	index := int(0.50 * float64(len(events)))

	return events[index].SelfTime

}

func (m *MetricSystem) P95(name string) uint64 {

	source := m.window[name]

	events := make([]Event, len(source))

	copy(events, source)

	sort.Slice(events, func(i, j int) bool {
		return events[i].SelfTime < events[j].SelfTime
	})

	if len(events) == 0 {
		return 0
	}

	index := int(0.95 * float64(len(events)))

	return events[index].SelfTime
}

func (m *MetricSystem) Count(function string) uint64 {

	amount_of_calls := len(m.window[function])

	return uint64(amount_of_calls)
}

func (m *MetricSystem) SelfTotal(function string) uint64 {

	list_of_events := m.window[function]

	totalSelfTime := 0

	for _, value := range list_of_events {
		totalSelfTime += int(value.SelfTime)
	}

	return uint64(totalSelfTime)

}

type nameSelfTime struct {
	name     string
	selfTime uint64
}

func (m *MetricSystem) TopBySelf(n int) []string {

	list_of_events := make([]nameSelfTime, 0, len(m.window))

	for key, _ := range m.window {

		self_time := m.SelfTotal(key)

		list_of_events = append(list_of_events, nameSelfTime{name: key, selfTime: self_time})

	}

	sort.Slice(list_of_events, func(i, j int) bool {
		return list_of_events[i].selfTime > list_of_events[j].selfTime
	})

	k := min(n, len(list_of_events))

	names := make([]string, 0, k)

	for _, e := range list_of_events[:k] {
		names = append(names, e.name)
	}
	return names
}

// Prune drops every event older than now - windowSize and returns how many it dropped.
// Precondition: each list is sorted by TimeStamp (Add appends in arrival order),
// otherwise the binary search finds the wrong cutting point.
func (m *MetricSystem) Prune(now time.Time) uint64 {

	// cut = now - window size
	cutoff := now.Add(-m.windowSize)

	var pruned uint64

	for name, events := range m.window {

		// binary search for the cutting point: the first index whose TimeStamp >= cutoff
		// everything before that index is older than the window
		cut := sort.Search(len(events), func(i int) bool {
			return !events[i].TimeStamp.Before(cutoff)
		})

		pruned += uint64(cut)

		// every event expired: remove the key, so a function that stopped being called disappears
		if cut == len(events) {
			delete(m.window, name)
			continue
		}

		// keep [cut:]: re-slicing is enough, no copy needed
		m.window[name] = events[cut:]
	}

	// amount of events dropped (self-metric of the observer)
	return pruned
}

func (m *MetricSystem) SelfPercent(name string) float64 {

	// total time

	totalTime := m.TotalTime()

	if totalTime == 0 {

		return 0.0
	}

	// get the function amount of time

	functionTime := m.SelfTotal(name)

	// divide and x 100

	percentage := (float64(functionTime) / float64(totalTime)) * 100

	return percentage

}

func (m *MetricSystem) TotalTime() uint64 {
	totalTime := 0

	for name := range m.window {
		totalTime += int(m.SelfTotal(name))
	}

	return uint64(totalTime)

}

// snapshot

type Snapshot struct {
	At          time.Time          `json:"at"`          // el "now" del tick
	WindowMs    int64              `json:"windowMs"`    // 10000 → el frontend sabe qué significa "los últimos X s"
	TotalSelfNs uint64             `json:"totalSelfNs"` // suma de todos → base del %
	Functions   []FunctionSnapshot `json:"functions"`
}

type FunctionSnapshot struct {
	Name        string  `json:"name"`
	Count       uint64  `json:"count"`
	SelfTotalNs uint64  `json:"selfTotalNs"`
	SelfShare   float64 `json:"selfShare"` // 0–100
	P50Ns       uint64  `json:"p50Ns"`
	P95Ns       uint64  `json:"p95Ns"`
}

func (m *MetricSystem) Snapshot(now time.Time) Snapshot {

	//

	totalSnap := Snapshot{}

	for name := range m.window {

		// name

		count := m.Count(name)

		selfTime := m.SelfTotal(name)

		selfPercent := m.SelfPercent(name)

		p50s := m.P50(name)

		p95s := m.P95(name)

		functionSnap := FunctionSnapshot{

			name,
			count,
			selfTime,
			selfPercent,
			p50s,
			p95s,
		}

		totalSnap.Functions = append(totalSnap.Functions, functionSnap)
	}

	totalSnap.At = now
	totalSnap.TotalSelfNs = m.TotalTime()
	totalSnap.WindowMs = m.windowSize.Milliseconds()

	return totalSnap

}
