package product

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type getterFunc func(ctx context.Context, id int64) (Product, Source, error)

func (f getterFunc) GetByID(ctx context.Context, id int64) (Product, Source, error) {
	return f(ctx, id)
}

func TestHandler(t *testing.T) {
	found := func(_ context.Context, id int64) (Product, Source, error) {
		return Product{ID: id, Name: "Test", PriceVND: 1000, Stock: 5}, SourceL2, nil
	}
	notFound := func(context.Context, int64) (Product, Source, error) { return Product{}, "", ErrNotFound }
	broken := func(context.Context, int64) (Product, Source, error) {
		return Product{}, "", errors.New("secret database detail")
	}
	slow := func(ctx context.Context, _ int64) (Product, Source, error) {
		<-ctx.Done()
		return Product{}, "", ctx.Err()
	}
	mustNotCall := func(context.Context, int64) (Product, Source, error) {
		t.Error("invalid id must not reach the database")
		return Product{}, "", nil
	}

	tests := []struct {
		name, id string
		get      getterFunc
		wantCode int
		wantBody string
	}{
		{"found", "1", found, 200, `{"id":1,"name":"Test","description":"","price_vnd":1000,"stock":5}`},
		{"not found", "1001", notFound, 404, `{"error":"product not found"}`},
		{"not a number", "abc", mustNotCall, 400, `{"error":"product id must be a positive integer"}`},
		{"zero", "0", mustNotCall, 400, `{"error":"product id must be a positive integer"}`},
		{"negative", "-1", mustNotCall, 400, `{"error":"product id must be a positive integer"}`},
		{"too large for int64", "99999999999999999999", mustNotCall, 400, `{"error":"product id must be a positive integer"}`},
		{"database error is not leaked", "1", broken, 500, `{"error":"internal server error"}`},
		{"timeout", "1", slow, 504, `{"error":"request timed out"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/products/{id}", Handler(tt.get, 20*time.Millisecond))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/products/"+tt.id, nil))

			if rec.Code != tt.wantCode {
				t.Errorf("HTTP code = %d, want %d", rec.Code, tt.wantCode)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			wantCache := ""
			if tt.wantCode == http.StatusOK {
				wantCache = "L2"
			}
			if got := rec.Header().Get("X-Cache"); got != wantCache {
				t.Errorf("X-Cache = %q, want %q", got, wantCache)
			}
		})
	}
}
