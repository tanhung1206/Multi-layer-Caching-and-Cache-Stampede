// Package dashboard phục vụ giao diện web, các thí nghiệm tương tác và kết quả
// benchmark chính thức.
package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"cachestampede/internal/cache"
	"cachestampede/internal/product"
	"cachestampede/internal/web"
)

const (
	waveInterval   = 500 * time.Millisecond // cứ mỗi 0,5 giây có một đợt request
	requestTimeout = 5 * time.Second
	hotProductID   = 1
)

// Params là cấu hình người dùng chọn trên dashboard.
type Params struct {
	Mode        cache.Mode `json:"mode"`
	Concurrency int        `json:"concurrency"` // số request đồng thời trong mỗi đợt
	L1TTLMS     int64      `json:"l1_ttl_ms"`
	L2TTLMS     int64      `json:"l2_ttl_ms"`
	DBDelayMS   int64      `json:"db_query_delay_ms"`
}

func (p Params) validate() error {
	if _, err := cache.ParseMode(string(p.Mode)); err != nil {
		return err
	}
	inRange := func(name string, v, min, max int64) error {
		if v < min || v > max {
			return fmt.Errorf("%s must be between %d and %d, got %d", name, min, max, v)
		}
		return nil
	}
	for _, err := range []error{
		inRange("concurrency", int64(p.Concurrency), 1, 200),
		inRange("l1_ttl_ms", p.L1TTLMS, 500, 5000),
		inRange("l2_ttl_ms", p.L2TTLMS, 500, 10000),
		inRange("db_query_delay_ms", p.DBDelayMS, 0, 500),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

func (p Params) L1TTL() time.Duration   { return time.Duration(p.L1TTLMS) * time.Millisecond }
func (p Params) L2TTL() time.Duration   { return time.Duration(p.L2TTLMS) * time.Millisecond }
func (p Params) DBDelay() time.Duration { return time.Duration(p.DBDelayMS) * time.Millisecond }

// waves là số đợt request. L1 có thể được nạp lại ngay trước khi L2 hết hạn, nên
// cả hai tầng chỉ chắc chắn cùng hết hạn sau L1 TTL + L2 TTL. Cộng thêm 2 giây để
// thấy hệ thống trở lại bình thường.
func (p Params) waves() int {
	return int((p.L1TTL() + p.L2TTL() + 2*time.Second) / waveInterval)
}

// Experiments chạy thí nghiệm tương tác, mỗi lúc một thí nghiệm.
//
// Mỗi thí nghiệm có bộ cache và bộ đếm riêng do newService tạo ra, nên không làm
// thay đổi cache, chế độ hay metrics của API chính mà benchmark đo.
type Experiments struct {
	newService func(Params) *cache.Service
	running    atomic.Bool
	started    atomic.Int64
}

func NewExperiments(newService func(Params) *cache.Service) *Experiments {
	return &Experiments{newService: newService}
}

// StatusHandler xử lý GET /api/experiments. Benchmark dùng nó để phát hiện có
// thí nghiệm chạy xen vào lúc đo.
func (e *Experiments) StatusHandler(w http.ResponseWriter, _ *http.Request) {
	web.WriteJSON(w, http.StatusOK, map[string]any{"running": e.running.Load(), "started": e.started.Load()})
}

// Các sự kiện gửi về trình duyệt, mỗi sự kiện một dòng JSON.
type startEvent struct {
	Type       string `json:"type"` // "start"
	Params     Params `json:"params"`
	IntervalMS int64  `json:"interval_ms"`
	Waves      int    `json:"waves"`
}

type tickEvent struct {
	Type          string          `json:"type"` // "tick"
	Wave          int             `json:"wave"`
	WaveDBQueries int64           `json:"wave_db_queries"` // số truy vấn trong khoảng 0,5 giây của đợt này
	Metrics       cache.Snapshot  `json:"metrics"`         // cộng dồn từ đầu thí nghiệm
	Cache         cache.KeyStatus `json:"cache"`
}

type resultEvent struct {
	Type    string         `json:"type"` // "result"
	Metrics cache.Snapshot `json:"metrics"`
	Errors  int            `json:"errors"`
	All     *latencyStats  `json:"all"`     // mọi request
	Expired *latencyStats  `json:"expired"` // các đợt rơi vào lúc cache hết hạn; null nếu không có
}

type latencyStats struct {
	Requests      int     `json:"requests"`
	P50MS         float64 `json:"p50_ms"`
	P95MS         float64 `json:"p95_ms"`
	P99MS         float64 `json:"p99_ms"`
	ThroughputRPS float64 `json:"throughput_rps,omitempty"`
}

// RunHandler xử lý POST /api/experiments: chạy một thí nghiệm và gửi số liệu về
// ngay trong lúc chạy.
func (e *Experiments) RunHandler(w http.ResponseWriter, r *http.Request) {
	var p Params
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p); err != nil {
		web.WriteError(w, http.StatusBadRequest, "body must be valid JSON")
		return
	}
	if err := p.validate(); err != nil {
		web.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !e.running.CompareAndSwap(false, true) {
		web.WriteError(w, http.StatusConflict, "another experiment is running")
		return
	}
	defer e.running.Store(false)
	e.started.Add(1)

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	encoder, controller := json.NewEncoder(w), http.NewResponseController(w)
	emit := func(event any) error {
		if err := encoder.Encode(event); err != nil {
			return err
		}
		return controller.Flush()
	}
	if err := run(r.Context(), e.newService(p), p, emit); err != nil && r.Context().Err() == nil {
		slog.Error("experiment failed", "error", err)
		emit(map[string]string{"type": "error", "message": "experiment failed, see backend logs"})
	}
}

// sample là kết quả của một request.
type sample struct {
	latency time.Duration
	end     time.Time
	source  product.Source
	err     error
}

func run(ctx context.Context, svc *cache.Service, p Params, emit func(any) error) error {
	waves := p.waves()
	if err := emit(startEvent{"start", p, waveInterval.Milliseconds(), waves}); err != nil {
		return err
	}
	// Nạp sẵn cache để thí nghiệm bắt đầu ở trạng thái bình thường. Request này
	// không tính vào kết quả.
	if _, _, err := svc.GetByID(ctx, hotProductID); err != nil {
		return fmt.Errorf("fill cache: %w", err)
	}
	base := svc.Metrics()

	samples := make([][]sample, waves)
	starts := make([]time.Time, waves)
	var wg sync.WaitGroup
	defer wg.Wait() // không bỏ lại request nào khi dừng giữa chừng

	begin := time.Now()
	var previousDB int64
	for i := range waves {
		starts[i] = time.Now()
		samples[i] = make([]sample, p.Concurrency)
		for j := range samples[i] {
			wg.Go(func() { samples[i][j] = request(ctx, svc) })
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(begin.Add(time.Duration(i+1) * waveInterval))):
		}
		metrics := svc.Metrics().Sub(base)
		status, err := svc.Status(ctx, hotProductID)
		if err != nil {
			return err
		}
		if err := emit(tickEvent{"tick", i, metrics.DBQueries - previousDB, metrics, status}); err != nil {
			return err
		}
		previousDB = metrics.DBQueries
	}
	wg.Wait()

	result := summarize(samples, starts)
	result.Metrics = svc.Metrics().Sub(base)
	return emit(result)
}

func request(ctx context.Context, svc *cache.Service) sample {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	start := time.Now()
	_, source, err := svc.GetByID(ctx, hotProductID)
	end := time.Now()
	return sample{latency: end.Sub(start), end: end, source: source, err: err}
}

// summarize tính latency của request thành công. Một đợt được coi là rơi vào lúc
// cache hết hạn nếu có request phải lấy dữ liệu từ database, hoặc bị lỗi.
func summarize(samples [][]sample, starts []time.Time) resultEvent {
	result := resultEvent{Type: "result"}
	var all, expired []float64
	var expiredTime time.Duration
	for i, wave := range samples {
		var latencies []float64
		lastEnd, missed := starts[i], false
		for _, s := range wave {
			if s.err != nil {
				result.Errors++
				missed = true
				continue
			}
			latencies = append(latencies, float64(s.latency.Microseconds())/1000)
			missed = missed || s.source == product.SourceDB
			if s.end.After(lastEnd) {
				lastEnd = s.end
			}
		}
		all = append(all, latencies...)
		if missed {
			expired = append(expired, latencies...)
			expiredTime += lastEnd.Sub(starts[i])
		}
	}
	result.All = stats(all)
	result.Expired = stats(expired)
	if result.Expired != nil && expiredTime > 0 {
		result.Expired.ThroughputRPS = float64(len(expired)) / expiredTime.Seconds()
	}
	return result
}

func stats(latencies []float64) *latencyStats {
	if len(latencies) == 0 {
		return nil
	}
	slices.Sort(latencies)
	return &latencyStats{
		Requests: len(latencies),
		P50MS:    percentile(latencies, 0.50),
		P95MS:    percentile(latencies, 0.95),
		P99MS:    percentile(latencies, 0.99),
	}
}

// percentile nội suy tuyến tính trên dãy đã sắp xếp.
func percentile(sorted []float64, p float64) float64 {
	pos := p * float64(len(sorted)-1)
	lo, frac := math.Modf(pos)
	i := int(lo)
	if i+1 >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	return sorted[i] + (sorted[i+1]-sorted[i])*frac
}
