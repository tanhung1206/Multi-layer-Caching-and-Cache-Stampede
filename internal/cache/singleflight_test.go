package cache

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"cachestampede/internal/product"
)

// gateDB giữ mọi truy vấn lại cho đến khi release được đóng.
type gateDB struct {
	fakeDB
	release chan struct{}
}

func (db gateDB) GetByID(ctx context.Context, id int64) (product.Product, error) {
	select {
	case <-db.release:
		return db.fakeDB.GetByID(ctx, id)
	case <-ctx.Done():
		return product.Product{}, ctx.Err()
	}
}

func newGated(t *testing.T, mode Mode, dbErr error) (*Service, chan struct{}) {
	release := make(chan struct{})
	db := gateDB{fakeDB{err: dbErr}, release}
	return NewService(NewL1(time.Minute), NewL2(newTestRedis(t), "", time.Minute), db, mode), release
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

const concurrent = 100

// stampede cho 100 request cùng vào khi cache trống, và chỉ mở database khi tất
// cả đã qua bước L1 miss.
func stampede(t *testing.T, s *Service, release chan struct{}, wantErr error) Snapshot {
	t.Helper()
	var wg sync.WaitGroup
	for range concurrent {
		wg.Go(func() {
			p, _, err := s.GetByID(t.Context(), 1)
			if !errors.Is(err, wantErr) {
				t.Errorf("error = %v, want %v", err, wantErr)
			}
			if wantErr == nil && p != testProduct {
				t.Errorf("product = %+v", p)
			}
		})
	}
	waitUntil(t, "all requests to miss L1", func() bool { return s.metrics.l1Misses.Load() == concurrent })
	if s.Mode() == ModeBaseline {
		waitUntil(t, "all requests to reach the database", func() bool { return s.metrics.dbQueries.Load() == concurrent })
	} else {
		time.Sleep(100 * time.Millisecond) // để mọi request kịp vào hàng chờ của Singleflight
	}
	close(release)
	wg.Wait()
	return counters(s)
}

func TestStampedeBaseline(t *testing.T) {
	s, release := newGated(t, ModeBaseline, nil)
	want := Snapshot{Mode: ModeBaseline, Requests: concurrent, L1Misses: concurrent, L2Misses: concurrent, DBQueries: concurrent}
	if got := stampede(t, s, release, nil); got != want {
		t.Errorf("metrics = %+v, want %+v", got, want)
	}
}

func TestStampedeTreatment(t *testing.T) {
	s, release := newGated(t, ModeTreatment, nil)
	want := Snapshot{Mode: ModeTreatment, Requests: concurrent, L1Misses: concurrent, L2Misses: 1, DBQueries: 1, Coalesced: concurrent - 1}
	if got := stampede(t, s, release, nil); got != want {
		t.Errorf("metrics = %+v, want %+v", got, want)
	}
	// Request được gộp không phải cache hit.
	if r := s.Metrics().OverallHitRate; r == nil || *r != 0 {
		t.Errorf("overall hit rate = %v, want 0", r)
	}
}

// Database lỗi: mọi request đang chờ nhận cùng lỗi, và lỗi không bị giữ lại.
func TestSingleflightSharesErrorOnce(t *testing.T) {
	dbErr := errors.New("database down")
	s, release := newGated(t, ModeTreatment, dbErr)
	if got := stampede(t, s, release, dbErr).DBQueries; got != 1 {
		t.Errorf("db queries = %d, want 1", got)
	}
	if _, _, err := s.GetByID(t.Context(), 1); !errors.Is(err, dbErr) {
		t.Errorf("error = %v, want %v", err, dbErr)
	}
	if got := counters(s).DBQueries; got != 2 {
		t.Errorf("db queries = %d, want 2: the next request must try again", got)
	}
}

func TestSingleflightKeysAreIndependent(t *testing.T) {
	s, release := newGated(t, ModeTreatment, nil)
	var wg sync.WaitGroup
	for _, id := range []int64{1, 2} {
		wg.Go(func() { s.GetByID(t.Context(), id) })
	}
	waitUntil(t, "both keys to query the database", func() bool { return s.metrics.dbQueries.Load() == 2 })
	close(release)
	wg.Wait()
}

// Request đầu tiên bị hủy: nó trả về ngay, còn request đang chờ vẫn có kết quả.
func TestSingleflightLeaderCanceled(t *testing.T) {
	s, release := newGated(t, ModeTreatment, nil)
	leaderCtx, cancelLeader := context.WithCancel(t.Context())
	leaderErr := make(chan error, 1)
	go func() {
		_, _, err := s.GetByID(leaderCtx, 1)
		leaderErr <- err
	}()
	waitUntil(t, "leader to query the database", func() bool { return s.metrics.dbQueries.Load() == 1 })

	type result struct {
		source product.Source
		err    error
	}
	follower := make(chan result, 1)
	go func() {
		_, source, err := s.GetByID(t.Context(), 1)
		follower <- result{source, err}
	}()
	waitUntil(t, "follower to miss L1", func() bool { return s.metrics.l1Misses.Load() == 2 })
	time.Sleep(50 * time.Millisecond)

	cancelLeader()
	if err := <-leaderErr; !errors.Is(err, context.Canceled) {
		t.Errorf("leader error = %v, want Canceled", err)
	}
	close(release)
	if r := <-follower; r.err != nil || r.source != product.SourceShared {
		t.Errorf("follower = %+v, want SHARED without error", r)
	}
	if got := counters(s).DBQueries; got != 1 {
		t.Errorf("db queries = %d, want 1", got)
	}
}

// Lượt load chung vẫn phải tuân theo giới hạn thời gian.
func TestSingleflightKeepsDeadline(t *testing.T) {
	s, _ := newGated(t, ModeTreatment, nil) // database không bao giờ trả lời
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, _, err := s.GetByID(ctx, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want DeadlineExceeded", err)
	}
}

// L1 hết hạn liên tục trong khi L2 còn: request đến trễ phải thấy L2, không được
// hỏi lại database. Test này thất bại nếu Singleflight chỉ bọc database.
func TestSingleflightLateArrivalUsesL2(t *testing.T) {
	s := NewService(NewL1(time.Microsecond), NewL2(newTestRedis(t), "", time.Minute), fakeDB{}, ModeTreatment)
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 50 {
				if _, _, err := s.GetByID(t.Context(), 1); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	got := counters(s)
	if got.DBQueries != 1 {
		t.Errorf("db queries = %d, want 1", got.DBQueries)
	}
	if sum := got.L1Hits + got.L2Hits + got.DBQueries + got.Coalesced; sum != got.Requests {
		t.Errorf("hits + db queries + coalesced = %d, want %d requests", sum, got.Requests)
	}
}

func TestParseMode(t *testing.T) {
	for _, m := range []Mode{ModeBaseline, ModeTreatment} {
		if got, err := ParseMode(string(m)); err != nil || got != m {
			t.Errorf("ParseMode(%q) = %q, %v", m, got, err)
		}
	}
	for _, s := range []string{"", "Baseline", "other"} {
		if _, err := ParseMode(s); err == nil {
			t.Errorf("ParseMode(%q) must fail", s)
		}
	}
}
