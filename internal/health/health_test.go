package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func up(context.Context) error   { return nil }
func down(context.Context) error { return errors.New("connection refused") }

// hang mô phỏng service bị treo: chỉ kết thúc khi context hết hạn.
func hang(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }

func TestHandler(t *testing.T) {
	tests := []struct {
		name                    string
		postgres, redis         Check
		wantCode                int
		wantStatus              string
		wantPostgres, wantRedis string
	}{
		{"all up", up, up, http.StatusOK, "ok", "up", "up"},
		{"redis down", up, down, http.StatusServiceUnavailable, "unavailable", "up", "down"},
		{"postgres down", down, up, http.StatusServiceUnavailable, "unavailable", "down", "up"},
		{"postgres hangs", hang, up, http.StatusServiceUnavailable, "unavailable", "down", "up"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := Handler(map[string]Check{"postgres": tt.postgres, "redis": tt.redis}, 50*time.Millisecond)
			rec := httptest.NewRecorder()
			h(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

			if rec.Code != tt.wantCode {
				t.Errorf("HTTP code = %d, want %d", rec.Code, tt.wantCode)
			}
			var got response
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("invalid JSON %q: %v", rec.Body.String(), err)
			}
			if got.Status != tt.wantStatus {
				t.Errorf("status = %q, want %q", got.Status, tt.wantStatus)
			}
			if s := got.Services["postgres"].Status; s != tt.wantPostgres {
				t.Errorf("postgres = %q, want %q", s, tt.wantPostgres)
			}
			if s := got.Services["redis"].Status; s != tt.wantRedis {
				t.Errorf("redis = %q, want %q", s, tt.wantRedis)
			}
		})
	}
}
