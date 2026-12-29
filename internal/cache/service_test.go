package cache

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"cachestampede/internal/product"
)

// newTestRedis kết nối Redis thật. Service "test" trong Compose luôn đặt
// TEST_REDIS_URL, trỏ tới database số 1 để không đụng vào cache của backend.
func newTestRedis(t *testing.T) *redis.Client {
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
	if err := rdb.FlushDB(t.Context()).Err(); err != nil {
		t.Fatal(err)
	}
	return rdb
}

// fakeDB chỉ có sản phẩm số 1.
type fakeDB struct{ err error }

func (db fakeDB) GetByID(_ context.Context, id int64) (product.Product, error) {
	if db.err != nil {
		return product.Product{}, db.err
	}
	if id != 1 {
		return product.Product{}, product.ErrNotFound
	}
	return testProduct, nil
}

var testProduct = product.Product{ID: 1, Name: "Sản phẩm", Description: "Mô tả", PriceVND: 1000, Stock: 5}

func mustGet(t *testing.T, s *Service, want product.Source) {
	t.Helper()
	p, source, err := s.GetByID(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if p != testProduct {
		t.Errorf("product = %+v, want %+v", p, testProduct)
	}
	if source != want {
		t.Errorf("source = %s, want %s", source, want)
	}
}

// counters bỏ các tỷ lệ (con trỏ) để so sánh được bằng ==.
func counters(s *Service) Snapshot {
	snap := s.Metrics()
	snap.L1HitRate, snap.L2HitRate, snap.OverallHitRate = nil, nil, nil
	return snap
}

func TestServiceLayers(t *testing.T) {
	const l1TTL, l2TTL = 300 * time.Millisecond, 1200 * time.Millisecond
	s := NewService(NewL1(l1TTL), NewL2(newTestRedis(t), "", l2TTL), fakeDB{}, ModeBaseline)

	mustGet(t, s, product.SourceDB) // cả hai tầng trống
	mustGet(t, s, product.SourceL1)
	time.Sleep(l1TTL + 50*time.Millisecond)
	mustGet(t, s, product.SourceL2) // L1 hết hạn, L2 còn
	mustGet(t, s, product.SourceL1) // L2 hit đã nạp lại L1
	time.Sleep(l2TTL)
	mustGet(t, s, product.SourceDB) // cả hai hết hạn

	want := Snapshot{Mode: ModeBaseline, Requests: 5, L1Hits: 2, L1Misses: 3, L2Hits: 1, L2Misses: 2, DBQueries: 2}
	if got := counters(s); got != want {
		t.Errorf("metrics = %+v, want %+v", got, want)
	}
	if r := s.Metrics().OverallHitRate; r == nil || *r != 0.6 {
		t.Errorf("overall hit rate = %v, want 0.6", r)
	}
}

func TestServiceDoesNotCacheFailures(t *testing.T) {
	dbErr := errors.New("database down")
	tests := []struct {
		name string
		db   fakeDB
		id   int64
		want error
	}{
		{"not found", fakeDB{}, 2, product.ErrNotFound},
		{"database error", fakeDB{err: dbErr}, 1, dbErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewService(NewL1(time.Minute), NewL2(newTestRedis(t), "", time.Minute), tt.db, ModeBaseline)
			for range 2 {
				if _, _, err := s.GetByID(t.Context(), tt.id); !errors.Is(err, tt.want) {
					t.Errorf("error = %v, want %v", err, tt.want)
				}
			}
			if got := counters(s).DBQueries; got != 2 {
				t.Errorf("db queries = %d, want 2", got)
			}
		})
	}
}

func TestServiceRedisDown(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialerRetries: 1, MaxRetries: -1})
	defer rdb.Close()
	s := NewService(NewL1(time.Minute), NewL2(rdb, "", time.Minute), fakeDB{}, ModeBaseline)

	mustGet(t, s, product.SourceDB)
	mustGet(t, s, product.SourceL1) // L1 vẫn hoạt động
	want := Snapshot{Mode: ModeBaseline, Requests: 2, L1Hits: 1, L1Misses: 1, L2Errors: 1, DBQueries: 1}
	if got := counters(s); got != want {
		t.Errorf("metrics = %+v, want %+v", got, want)
	}
}

func TestServiceCanceledRequestSkipsDatabase(t *testing.T) {
	s := NewService(NewL1(time.Minute), NewL2(newTestRedis(t), "", time.Minute), fakeDB{}, ModeBaseline)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, _, err := s.GetByID(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want Canceled", err)
	}
	if got := counters(s).DBQueries; got != 0 {
		t.Errorf("db queries = %d, want 0", got)
	}
}

func TestStatusHandlerDoesNotTouchCache(t *testing.T) {
	s := NewService(NewL1(time.Minute), NewL2(newTestRedis(t), "", time.Minute), fakeDB{}, ModeBaseline)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/products/{id}/cache", s.StatusHandler)
	get := func() KeyStatus {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/products/1/cache", nil))
		var st KeyStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("HTTP %d, body %s, error %v", rec.Code, rec.Body, err)
		}
		return st
	}

	if st := get(); st.L1.Cached || st.L2.Cached {
		t.Errorf("before any request: %+v, want nothing cached", st)
	}
	mustGet(t, s, product.SourceDB)
	before := counters(s)
	if st := get(); !st.L1.Cached || !st.L2.Cached || st.L1.TTLMS <= 0 || st.L2.TTLMS <= 0 {
		t.Errorf("after a request: %+v, want both layers cached", st)
	}
	if after := counters(s); after != before {
		t.Errorf("status endpoint changed metrics: %+v -> %+v", before, after)
	}
}

func TestSetModeHandler(t *testing.T) {
	tests := []struct {
		body     string
		wantCode int
		wantMode Mode
	}{
		{`{"mode":"treatment"}`, http.StatusOK, ModeTreatment},
		{`{"mode":"baseline"}`, http.StatusOK, ModeBaseline},
		{`{"mode":"other"}`, http.StatusBadRequest, ModeBaseline},
		{`not json`, http.StatusBadRequest, ModeBaseline},
	}
	s := NewService(nil, nil, nil, ModeBaseline)
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		s.SetModeHandler(rec, httptest.NewRequest(http.MethodPut, "/api/mode", strings.NewReader(tt.body)))
		if rec.Code != tt.wantCode || s.Mode() != tt.wantMode {
			t.Errorf("%s: HTTP %d, mode %s; want %d, %s", tt.body, rec.Code, s.Mode(), tt.wantCode, tt.wantMode)
		}
	}
}
