package main

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestSummarize(t *testing.T) {
	tests := []struct {
		in   []float64
		want Stat
	}{
		{[]float64{7}, Stat{7, 7, 7, 1}},
		{[]float64{5, 1, 3}, Stat{3, 1, 5, 3}},
		{[]float64{4, 1, 3, 2}, Stat{2.5, 1, 4, 4}},
		{[]float64{100, 1, 2, 3, 4}, Stat{3, 1, 100, 5}},
	}
	for _, tt := range tests {
		if got := summarize(tt.in); got != tt.want {
			t.Errorf("summarize(%v) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

// rawSummary dựng file k6 của 10 request: 2 trúng L1, 1 trúng L2, 1 xuống DB, 6 được gộp.
func rawSummary(t *testing.T, override map[string]float64) k6Summary {
	t.Helper()
	gauges := map[string]float64{
		"requests": 10, "l1_hits": 2, "l1_misses": 8, "l2_hits": 1, "l2_misses": 1, "l2_errors": 0, "db_queries": 1, "coalesced": 6,
	}
	counters := map[string]float64{"product_requests": 10, "product_errors": 1, "new_connections": 0}
	metrics := map[string]any{
		"latency_ms":      map[string]any{"values": map[string]float64{"med": 50, "p(95)": 60, "p(99)": 70}},
		"start_offset_ms": map[string]any{"values": map[string]float64{"min": 1, "max": 4}},
		"end_offset_ms":   map[string]any{"values": map[string]float64{"min": 50, "max": 91}},
	}
	for name, v := range gauges {
		if o, ok := override[name]; ok {
			v = o
		}
		metrics["server_"+name] = map[string]any{"values": map[string]float64{"value": v}}
	}
	metrics["demo_experiments"] = map[string]any{"values": map[string]float64{"value": override["demo_experiments"]}}
	for name, v := range counters {
		if o, ok := override[name]; ok {
			v = o
		}
		metrics[name] = map[string]any{"values": map[string]float64{"count": v}}
	}
	data, err := json.Marshal(map[string]any{"metrics": metrics})
	if err != nil {
		t.Fatal(err)
	}
	var s k6Summary
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestValues(t *testing.T) {
	got, err := rawSummary(t, nil).values()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{
		"db_queries": 1, "coalesced": 6, "requests": 10,
		"l1_hit_rate": 0.2, "l2_hit_rate": 0.5,
		"overall_hit_rate": 0.3, // request được gộp không được tính là hit
		"p50_ms":           50, "p95_ms": 60, "p99_ms": 70,
		"error_rate": 0.1, "throughput_rps": 100, "start_spread_ms": 3,
	}
	for _, name := range metricNames {
		if math.Abs(got[name]-want[name]) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got[name], want[name])
		}
	}
}

func TestValuesRejectsBadRuns(t *testing.T) {
	if _, err := rawSummary(t, map[string]float64{"requests": 11}).values(); err == nil {
		t.Error("a request from outside k6 must be rejected")
	}
	if _, err := rawSummary(t, map[string]float64{"new_connections": 1}).values(); err == nil {
		t.Error("a request that opened a connection must be rejected")
	}
	if _, err := rawSummary(t, map[string]float64{"demo_experiments": 1}).values(); err == nil {
		t.Error("a dashboard experiment during the run must be rejected")
	}
	s := rawSummary(t, nil)
	delete(s.Metrics, "server_db_queries")
	if _, err := s.values(); err == nil {
		t.Error("a missing metric must be rejected, not read as 0")
	}
}

func TestReductionUsesMedians(t *testing.T) {
	var runs []Run
	add := func(mode string, db, latency float64) {
		runs = append(runs, Run{"hot", 100, mode, 1, map[string]float64{"db_queries": db, "p50_ms": latency, "p95_ms": latency, "p99_ms": latency}})
	}
	for _, db := range []float64{100, 100, 40} {
		add("baseline", db, 200)
	}
	for _, db := range []float64{1, 1, 9} {
		add("treatment", db, 150)
	}
	got := reductionTable(aggregate(runs, []string{"hot"}, []int{100}))
	for _, want := range []string{"100 → 1", "99.0%", "-25.0%"} {
		if !strings.Contains(got, want) {
			t.Errorf("table does not contain %q:\n%s", want, got)
		}
	}
}

func TestParseLevels(t *testing.T) {
	if got, err := parseLevels("10, 50"); err != nil || len(got) != 2 || got[1] != 50 {
		t.Errorf("parseLevels = %v, %v", got, err)
	}
	for _, s := range []string{"", "a", "0", "10,-1"} {
		if _, err := parseLevels(s); err == nil {
			t.Errorf("parseLevels(%q) must fail", s)
		}
	}
}
