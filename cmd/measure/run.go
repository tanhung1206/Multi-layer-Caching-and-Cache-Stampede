package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// Run là kết quả của một lần đo.
type Run struct {
	Scenario string `json:"scenario"`
	VUs      int    `json:"vus"`
	Mode     string `json:"mode"`
	Number   int    `json:"run"`

	// Values chứa các chỉ số theo tên trong metricNames. Chỉ số không có nghĩa
	// (ví dụ L2 hit rate khi không có lượt tra L2 nào) thì không có trong map.
	Values map[string]float64 `json:"values"`
}

// metricNames là các chỉ số được báo cáo, theo thứ tự cột trong runs.csv.
var metricNames = []string{
	"db_queries", "coalesced",
	"l1_hit_rate", "l2_hit_rate", "overall_hit_rate",
	"p50_ms", "p95_ms", "p99_ms",
	"throughput_rps", "error_rate",
	"requests", "start_spread_ms",
}

// k6Summary là phần cần dùng trong file JSON mà k6 ghi ra.
type k6Summary struct {
	Metrics map[string]struct {
		Values map[string]float64 `json:"values"`
	} `json:"metrics"`
}

func readRaw(path string) (map[string]float64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s k6Summary
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	values, err := s.values()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return values, nil
}

func (s k6Summary) values() (map[string]float64, error) {
	var missing error
	get := func(metric, stat string) float64 {
		v, ok := s.Metrics[metric].Values[stat]
		if !ok && missing == nil {
			missing = fmt.Errorf("missing %s %s", metric, stat)
		}
		return v
	}
	server := func(name string) float64 { return get("server_"+name, "value") }

	requests, failed := get("product_requests", "count"), get("product_errors", "count")
	out := map[string]float64{
		"db_queries":      server("db_queries"),
		"coalesced":       server("coalesced"),
		"p50_ms":          get("latency_ms", "med"),
		"p95_ms":          get("latency_ms", "p(95)"),
		"p99_ms":          get("latency_ms", "p(99)"),
		"requests":        requests,
		"start_spread_ms": get("start_offset_ms", "max") - get("start_offset_ms", "min"),
	}
	l1Hits, l2Hits := server("l1_hits"), server("l2_hits")
	ratio := func(name string, part, total float64) {
		if total > 0 {
			out[name] = part / total
		}
	}
	ratio("l1_hit_rate", l1Hits, l1Hits+server("l1_misses"))
	ratio("l2_hit_rate", l2Hits, l2Hits+server("l2_misses")+server("l2_errors"))
	ratio("overall_hit_rate", l1Hits+l2Hits, server("requests"))
	ratio("error_rate", failed, requests)
	ratio("throughput_rps", (requests-failed)*1000, get("end_offset_ms", "max")-get("start_offset_ms", "min"))

	newConnections, demoExperiments := get("new_connections", "count"), get("demo_experiments", "value")
	if missing != nil {
		return nil, missing
	}
	if newConnections > 0 {
		return nil, fmt.Errorf("%v requests had to open a new connection, latency is not comparable", newConnections)
	}
	if demoExperiments > 0 {
		return nil, fmt.Errorf("someone ran an experiment on the dashboard, do not use it while measuring")
	}
	// Có request ngoài k6 (ví dụ ai đó mở trình duyệt) thì số đếm bị lẫn.
	if server("requests") != requests {
		return nil, fmt.Errorf("k6 sent %v requests but the backend counted %v: do not use the API while measuring", requests, server("requests"))
	}
	return out, nil
}
