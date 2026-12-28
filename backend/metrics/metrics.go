package metrics

import (
	"sort"
)

// define the structures that is gonna be used in metrics

type Event struct {
	FunctionName string
	TotalTime    uint32
	SelfTime     uint32
	TimeStamp    uint32
}

// define the functions that metrics is going to use

type MetricSystem struct {
	// hashmap window for p95 or p99 or p50 per functionName
	window map[string][]Event
}

// initialize the Metric System

func NewMetricSystem() *MetricSystem {
	return &MetricSystem{
		// self time of each function, sliding window approach
		// includes P99, p95
		// Count will be the length of the last 10 seconds
		// self time will be the last value of the window
		// top k will use self_time to get the list
		window: make(map[string][]Event),
	}
}

// define the functions of the metric System

func (m *MetricSystem) Add(metric Event) {

	// add in the hashmap

	m.window[metric.FunctionName] = append(m.window[metric.FunctionName], metric)

}

func (m *MetricSystem) P99(name string) uint32 {

	source := m.window[name]

	events := make([]Event, len(source))

	copy(events, source)

	sort.Slice(events, func(i, j int) bool {
		return events[i].SelfTime < events[j].SelfTime
	})

	if len(events) == 0 {
		return 0
	}

	index := int(0.99 * float64(len(events)))

	return events[index].SelfTime

}

func (m *MetricSystem) P95(name string) uint32 {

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

func (m *MetricSystem) Count(function string) uint32 {

	amount_of_calls := len(m.window[function])

	return uint32(amount_of_calls)
}

func (m *MetricSystem) SelfTotal(function string) uint64 {

	list_of_events := m.window[function]

	last_event := list_of_events[len(list_of_events)-1]

	return uint64(last_event.SelfTime)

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
