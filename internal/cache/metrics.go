package cache

import "sync/atomic"

// metrics đếm từ lúc backend khởi động.
type metrics struct {
	requests, l1Hits, l1Misses, l2Hits, l2Misses, l2Errors, dbQueries, coalesced atomic.Int64
}

// Snapshot là giá trị các bộ đếm tại một thời điểm.
//
// Các bộ đếm được đọc lần lượt, nên khi đang có request chạy chúng có thể lệch
// nhau vài đơn vị. Khi không có request nào đang chạy thì khớp chính xác.
type Snapshot struct {
	Mode      Mode  `json:"mode"` // chế độ hiện tại
	Requests  int64 `json:"requests"`
	L1Hits    int64 `json:"l1_hits"`
	L1Misses  int64 `json:"l1_misses"`
	L2Hits    int64 `json:"l2_hits"`
	L2Misses  int64 `json:"l2_misses"`
	L2Errors  int64 `json:"l2_errors"` // Redis lỗi khi đọc, không tính là miss
	DBQueries int64 `json:"db_queries"`
	Coalesced int64 `json:"coalesced"` // chờ và dùng chung kết quả của request khác; không phải cache hit

	// Tỷ lệ từ 0 đến 1; null khi chưa có lượt tra cứu nào.
	L1HitRate      *float64 `json:"l1_hit_rate"`      // l1_hits / số lần tra L1
	L2HitRate      *float64 `json:"l2_hit_rate"`      // l2_hits / số lần tra L2
	OverallHitRate *float64 `json:"overall_hit_rate"` // (l1_hits + l2_hits) / requests
}

func (m *metrics) snapshot(mode Mode) Snapshot {
	s := Snapshot{
		Mode:      mode,
		Requests:  m.requests.Load(),
		L1Hits:    m.l1Hits.Load(),
		L1Misses:  m.l1Misses.Load(),
		L2Hits:    m.l2Hits.Load(),
		L2Misses:  m.l2Misses.Load(),
		L2Errors:  m.l2Errors.Load(),
		DBQueries: m.dbQueries.Load(),
		Coalesced: m.coalesced.Load(),
	}
	return s.withRates()
}

// Sub trả về phần tăng thêm của các bộ đếm kể từ lần chụp before.
func (s Snapshot) Sub(before Snapshot) Snapshot {
	s.Requests -= before.Requests
	s.L1Hits -= before.L1Hits
	s.L1Misses -= before.L1Misses
	s.L2Hits -= before.L2Hits
	s.L2Misses -= before.L2Misses
	s.L2Errors -= before.L2Errors
	s.DBQueries -= before.DBQueries
	s.Coalesced -= before.Coalesced
	return s.withRates()
}

func (s Snapshot) withRates() Snapshot {
	s.L1HitRate = rate(s.L1Hits, s.L1Hits+s.L1Misses)
	s.L2HitRate = rate(s.L2Hits, s.L2Hits+s.L2Misses+s.L2Errors)
	s.OverallHitRate = rate(s.L1Hits+s.L2Hits, s.Requests)
	return s
}

func rate(part, total int64) *float64 {
	if total == 0 {
		return nil
	}
	r := float64(part) / float64(total)
	return &r
}
