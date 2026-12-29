package cache

import (
	"context"
	"log/slog"
	"strconv"
	"sync/atomic"

	"golang.org/x/sync/singleflight"

	"cachestampede/internal/product"
)

// Database là nguồn dữ liệu gốc, được hỏi khi cả hai tầng cache đều miss.
type Database interface {
	GetByID(ctx context.Context, id int64) (product.Product, error)
}

// Service đọc sản phẩm theo mô hình cache-aside: L1, rồi L2, rồi database.
type Service struct {
	l1      *L1
	l2      *L2
	db      Database
	metrics metrics

	treatment atomic.Bool // true: dùng Singleflight
	flights   singleflight.Group
}

func NewService(l1 *L1, l2 *L2, db Database, mode Mode) *Service {
	s := &Service{l1: l1, l2: l2, db: db}
	s.SetMode(mode)
	return s
}

func (s *Service) SetMode(m Mode) { s.treatment.Store(m == ModeTreatment) }

func (s *Service) Mode() Mode {
	if s.treatment.Load() {
		return ModeTreatment
	}
	return ModeBaseline
}

// Metrics trả về giá trị hiện tại của các bộ đếm.
func (s *Service) Metrics() Snapshot { return s.metrics.snapshot(s.Mode()) }

func cacheKey(id int64) string {
	return "product:" + strconv.FormatInt(id, 10)
}

// GetByID trả về sản phẩm và nơi lấy được nó.
func (s *Service) GetByID(ctx context.Context, id int64) (product.Product, product.Source, error) {
	key := cacheKey(id)
	s.metrics.requests.Add(1)

	if p, ok := s.l1.Get(key); ok {
		s.metrics.l1Hits.Add(1)
		return p, product.SourceL1, nil
	}
	s.metrics.l1Misses.Add(1)

	// Đây là khác biệt duy nhất giữa hai chế độ: cùng gọi load, trực tiếp hoặc
	// qua Singleflight.
	if s.treatment.Load() {
		return s.loadShared(ctx, id, key)
	}
	return s.load(ctx, id, key)
}

// loaded là kết quả của một lượt load, dùng chung cho mọi request đang chờ.
type loaded struct {
	product product.Product
	source  product.Source
}

// loadShared gộp các request cùng key đang chạy đồng thời thành một lượt load.
//
// Singleflight bọc cả bước hỏi L2, không chỉ database. Nhờ vậy request đến ngay
// sau khi lượt trước kết thúc sẽ thấy dữ liệu trong L2 thay vì hỏi lại database.
func (s *Service) loadShared(ctx context.Context, id int64, key string) (product.Product, product.Source, error) {
	// Result.Shared bằng true cho cả request chạy load, nên không dùng nó để đếm
	// số request được gộp. ranLoad chỉ bằng true ở đúng request chạy load.
	ranLoad := false
	result := s.flights.DoChan(key, func() (any, error) {
		ranLoad = true
		// Client đầu tiên ngắt kết nối không được làm hỏng kết quả của các request
		// đang chờ chung, nhưng vẫn giữ nguyên giới hạn thời gian.
		loadCtx := context.WithoutCancel(ctx)
		if deadline, ok := ctx.Deadline(); ok {
			var cancel context.CancelFunc
			loadCtx, cancel = context.WithDeadline(loadCtx, deadline)
			defer cancel()
		}
		p, source, err := s.load(loadCtx, id, key)
		return loaded{p, source}, err
	})

	select {
	case <-ctx.Done():
		return product.Product{}, "", ctx.Err()
	case r := <-result:
		if !ranLoad {
			s.metrics.coalesced.Add(1)
		}
		if r.Err != nil {
			return product.Product{}, "", r.Err
		}
		v := r.Val.(loaded)
		if !ranLoad {
			return v.product, product.SourceShared, nil
		}
		return v.product, v.source, nil
	}
}

// load hỏi L2 rồi database, và lưu kết quả lên các tầng cache phía trên.
// Lỗi và sản phẩm không tồn tại không được cache.
func (s *Service) load(ctx context.Context, id int64, key string) (product.Product, product.Source, error) {
	p, ok, err := s.l2.Get(ctx, key)
	switch {
	case ok:
		s.metrics.l2Hits.Add(1)
		s.l1.Set(key, p)
		return p, product.SourceL2, nil
	case err == nil:
		s.metrics.l2Misses.Add(1)
	default:
		s.metrics.l2Errors.Add(1)
		// Request đã bị hủy hoặc hết giờ thì dừng, không hỏi database nữa.
		if ctx.Err() != nil {
			return product.Product{}, "", ctx.Err()
		}
		// Redis chỉ là cache: nếu nó lỗi thì vẫn phục vụ được từ database.
		slog.Warn("l2 cache unavailable, falling back to database", "error", err)
	}

	s.metrics.dbQueries.Add(1)
	p, err = s.db.GetByID(ctx, id)
	if err != nil {
		return product.Product{}, "", err
	}
	if err := s.l2.Set(ctx, key, p); err != nil {
		slog.Warn("write l2 cache", "error", err)
	}
	s.l1.Set(key, p)
	return p, product.SourceDB, nil
}
