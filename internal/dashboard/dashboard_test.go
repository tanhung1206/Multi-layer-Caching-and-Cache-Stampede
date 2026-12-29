package dashboard

import (
	"bufio"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"cachestampede/internal/cache"
	"cachestampede/internal/product"
)

// slowDB trả lời sau 50 ms, như PostgreSQL trong cấu hình mặc định.
type slowDB struct{}

func (slowDB) GetByID(ctx context.Context, id int64) (product.Product, error) {
	select {
	case <-time.After(50 * time.Millisecond):
		return product.Product{ID: id}, nil
	case <-ctx.Done():
		return product.Product{}, ctx.Err()
	}
}

func newTestExperiments(t *testing.T) *Experiments {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("TEST_REDIS_URL is not set")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opts)
	t.Cleanup(func() { rdb.Close() })
	return NewExperiments(func(p Params) *cache.Service {
		return cache.NewService(cache.NewL1(p.L1TTL()), cache.NewL2(rdb, "test-demo:"+t.Name()+string(p.Mode)+":", p.L2TTL()), slowDB{}, p.Mode)
	})
}

func body(mode string) string {
	return `{"mode":"` + mode + `","concurrency":20,"l1_ttl_ms":500,"l2_ttl_ms":500,"db_query_delay_ms":50}`
}

func TestExperimentShowsStampede(t *testing.T) {
	tests := []struct {
		mode              string
		wantPeak          int64 // số truy vấn nhiều nhất trong một đợt
		wantCoalescedZero bool
	}{
		{"baseline", 20, true},
		{"treatment", 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			e := newTestExperiments(t)
			rec := httptest.NewRecorder()
			e.RunHandler(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body(tt.mode))))
			if rec.Code != http.StatusOK {
				t.Fatalf("HTTP %d: %s", rec.Code, rec.Body)
			}

			var peak, total int64
			var ticks int
			var result resultEvent
			lines := bufio.NewScanner(rec.Body)
			for lines.Scan() {
				var tick tickEvent
				if err := json.Unmarshal(lines.Bytes(), &tick); err != nil {
					t.Fatal(err)
				}
				switch tick.Type {
				case "tick":
					ticks++
					peak = max(peak, tick.WaveDBQueries)
					total += tick.WaveDBQueries
				case "result":
					if err := json.Unmarshal(lines.Bytes(), &result); err != nil {
						t.Fatal(err)
					}
				}
			}
			if peak != tt.wantPeak {
				t.Errorf("peak db queries = %d, want %d", peak, tt.wantPeak)
			}
			m := result.Metrics
			if ticks != 6 || m.Requests != 6*20 || result.Errors != 0 {
				t.Errorf("ticks = %d, requests = %d, errors = %d; want 6, 120, 0", ticks, m.Requests, result.Errors)
			}
			if total != m.DBQueries {
				t.Errorf("sum of ticks = %d, final db queries = %d", total, m.DBQueries)
			}
			if (m.Coalesced == 0) != tt.wantCoalescedZero {
				t.Errorf("coalesced = %d", m.Coalesced)
			}
			if result.Expired == nil || result.Expired.P50MS < 50 {
				t.Errorf("expired latency = %+v, want p50 of at least 50 ms", result.Expired)
			}
		})
	}
}

func TestOnlyOneExperimentAtATime(t *testing.T) {
	e := newTestExperiments(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.RunHandler(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(body("baseline"))))
	}()
	for !e.running.Load() {
		time.Sleep(time.Millisecond)
	}
	rec := httptest.NewRecorder()
	e.RunHandler(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body("baseline"))))
	if rec.Code != http.StatusConflict {
		t.Errorf("second experiment: HTTP %d, want 409", rec.Code)
	}

	// Đóng trình duyệt giữa chừng thì thí nghiệm dừng và nhường chỗ cho lần sau.
	cancel()
	<-done
	if e.running.Load() || e.started.Load() != 1 {
		t.Errorf("running = %v, started = %d; want false, 1", e.running.Load(), e.started.Load())
	}
}

func TestRunHandlerRejectsInvalidParams(t *testing.T) {
	e := NewExperiments(func(Params) *cache.Service { t.Error("must not start"); return nil })
	valid := body("baseline")
	for _, b := range []string{
		"not json",
		strings.Replace(valid, "baseline", "other", 1),
		strings.Replace(valid, `"concurrency":20`, `"concurrency":0`, 1),
		strings.Replace(valid, `"concurrency":20`, `"concurrency":201`, 1),
		strings.Replace(valid, `"l1_ttl_ms":500`, `"l1_ttl_ms":0`, 1),
		strings.Replace(valid, `"l2_ttl_ms":500`, `"l2_ttl_ms":10001`, 1),
		strings.Replace(valid, `"db_query_delay_ms":50`, `"db_query_delay_ms":501`, 1),
	} {
		rec := httptest.NewRecorder()
		e.RunHandler(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(b)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: HTTP %d, want 400", b, rec.Code)
		}
	}
}

func TestPercentile(t *testing.T) {
	values := []float64{10, 20, 30, 40, 50}
	for p, want := range map[float64]float64{0: 10, 0.5: 30, 0.95: 48, 1: 50} {
		if got := percentile(values, p); math.Abs(got-want) > 1e-9 {
			t.Errorf("percentile(%v) = %v, want %v", p, got, want)
		}
	}
}

func TestLatestOfficialSkipsTrialRuns(t *testing.T) {
	dir := t.TempDir()
	write := func(name, environment string, cells int) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		summary := "[" + strings.TrimSuffix(strings.Repeat(`{"scenario":"hot"},`, cells), ",") + "]"
		os.WriteFile(filepath.Join(path, "environment.json"), []byte(environment), 0o644)
		os.WriteFile(filepath.Join(path, "summary.json"), []byte(summary), 0o644)
	}
	if _, ok := latestOfficial(dir); ok {
		t.Error("empty directory must have no result")
	}
	const full = `{"runs_per_cell":5,"concurrency_levels":[10,50,100,200]}`
	write("20260101T000000Z", full, 16)
	write("20260102T000000Z", full, 16)
	write("20260103T000000Z", `{"runs_per_cell":1,"concurrency_levels":[10,50,100,200]}`, 16)
	write("20260104T000000Z", `{"runs_per_cell":5,"concurrency_levels":[10]}`, 4)
	write("20260105T000000Z", full, 8) // chỉ có một kịch bản
	os.MkdirAll(filepath.Join(dir, "pool-check-50"), 0o755)
	if b, ok := latestOfficial(dir); !ok || b.Name != "20260102T000000Z" {
		t.Errorf("latestOfficial = %q, %v; want 20260102T000000Z", b.Name, ok)
	}
}
