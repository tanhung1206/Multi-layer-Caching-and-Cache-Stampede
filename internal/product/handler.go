package product

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"cachestampede/internal/web"
)

// Getter là nguồn cung cấp sản phẩm cho Handler.
type Getter interface {
	GetByID(ctx context.Context, id int64) (Product, Source, error)
}

// Handler xử lý GET /api/products/{id}.
// Header X-Cache cho biết sản phẩm lấy từ L1, L2, DB hay SHARED.
func Handler(products Getter, timeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ParseID(r)
		if !ok {
			web.WriteError(w, http.StatusBadRequest, "product id must be a positive integer")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		p, source, err := products.GetByID(ctx, id)
		switch {
		case err == nil:
			w.Header().Set("X-Cache", string(source))
			web.WriteJSON(w, http.StatusOK, p)
		case errors.Is(err, ErrNotFound):
			web.WriteError(w, http.StatusNotFound, "product not found")
		case r.Context().Err() != nil:
			// Client đã ngắt kết nối, không còn ai nhận response.
		case errors.Is(err, context.DeadlineExceeded):
			slog.Error("get product timed out", "id", id, "error", err)
			web.WriteError(w, http.StatusGatewayTimeout, "request timed out")
		default:
			// Chi tiết lỗi chỉ ghi vào log, không trả cho client.
			slog.Error("get product failed", "id", id, "error", err)
			web.WriteError(w, http.StatusInternalServerError, "internal server error")
		}
	}
}

// ParseID đọc {id} trên đường dẫn, chỉ chấp nhận số nguyên dương.
func ParseID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}
