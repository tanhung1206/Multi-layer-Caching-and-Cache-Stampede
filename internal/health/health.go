// Package health cung cấp endpoint kiểm tra kết nối tới PostgreSQL và Redis.
package health

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"cachestampede/internal/web"
)

// Check trả về nil nếu service phụ thuộc còn phản hồi.
type Check func(ctx context.Context) error

type result struct {
	Status    string  `json:"status"` // "up" hoặc "down"
	LatencyMS float64 `json:"latency_ms"`
}

type response struct {
	Status   string            `json:"status"` // "ok" hoặc "unavailable"
	Services map[string]result `json:"services"`
}

// Handler ping thật tất cả service mỗi lần được gọi.
// Trả 200 nếu tất cả đều "up", 503 nếu có ít nhất một service "down".
func Handler(checks map[string]Check, timeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		resp := response{Status: "ok", Services: make(map[string]result, len(checks))}
		code := http.StatusOK

		// Chạy song song để một service bị treo không làm hết timeout của service kia.
		var wg sync.WaitGroup
		var mu sync.Mutex // bảo vệ resp và code
		for name, check := range checks {
			wg.Go(func() {
				start := time.Now()
				err := check(ctx)
				res := result{Status: "up", LatencyMS: float64(time.Since(start).Microseconds()) / 1000}

				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					// Chi tiết lỗi chỉ ghi vào log, không trả ra ngoài.
					slog.Warn("health check failed", "service", name, "error", err)
					res.Status = "down"
					resp.Status = "unavailable"
					code = http.StatusServiceUnavailable
				}
				resp.Services[name] = res
			})
		}
		wg.Wait()

		web.WriteJSON(w, code, resp)
	}
}
