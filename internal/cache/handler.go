package cache

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"cachestampede/internal/product"
	"cachestampede/internal/web"
)

// MetricsHandler xử lý GET /api/metrics.
func (s *Service) MetricsHandler(w http.ResponseWriter, _ *http.Request) {
	web.WriteJSON(w, http.StatusOK, s.Metrics())
}

type modeBody struct {
	Mode Mode `json:"mode"`
}

// SetModeHandler xử lý PUT /api/mode với body {"mode":"baseline"} hoặc
// {"mode":"treatment"}. Đổi chế độ không xóa cache và không đặt lại bộ đếm.
func (s *Service) SetModeHandler(w http.ResponseWriter, r *http.Request) {
	var body modeBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		web.WriteError(w, http.StatusBadRequest, "body must be JSON with a mode field")
		return
	}
	mode, err := ParseMode(string(body.Mode))
	if err != nil {
		web.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.SetMode(mode)
	slog.Info("mode changed", "mode", mode)
	web.WriteJSON(w, http.StatusOK, modeBody{Mode: mode})
}

// LayerStatus là trạng thái của một sản phẩm ở một tầng cache.
type LayerStatus struct {
	Cached bool  `json:"cached"`
	TTLMS  int64 `json:"ttl_ms"` // thời gian còn lại; 0 nếu không có trong cache
}

type KeyStatus struct {
	Key string      `json:"key"`
	L1  LayerStatus `json:"l1"`
	L2  LayerStatus `json:"l2"`
}

// Status chỉ xem trạng thái: không nạp cache, không làm thay đổi metrics.
func (s *Service) Status(ctx context.Context, id int64) (KeyStatus, error) {
	key := cacheKey(id)
	l2TTL, l2OK, err := s.l2.TTL(ctx, key)
	if err != nil {
		return KeyStatus{}, err
	}
	l1TTL, l1OK := s.l1.TTL(key)
	return KeyStatus{
		Key: key,
		L1:  LayerStatus{Cached: l1OK, TTLMS: l1TTL.Milliseconds()},
		L2:  LayerStatus{Cached: l2OK, TTLMS: l2TTL.Milliseconds()},
	}, nil
}

// StatusHandler xử lý GET /api/products/{id}/cache.
func (s *Service) StatusHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := product.ParseID(r)
	if !ok {
		web.WriteError(w, http.StatusBadRequest, "product id must be a positive integer")
		return
	}
	status, err := s.Status(r.Context(), id)
	if err != nil {
		slog.Warn("read l2 cache status", "error", err)
		web.WriteError(w, http.StatusServiceUnavailable, "redis unavailable")
		return
	}
	web.WriteJSON(w, http.StatusOK, status)
}
