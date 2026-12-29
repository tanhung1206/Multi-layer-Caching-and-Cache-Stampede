package product

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// newTestDB kết nối PostgreSQL thật. Service "test" trong Compose luôn đặt TEST_DATABASE_URL.
func newTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func TestRepositorySetupAndGet(t *testing.T) {
	db := newTestDB(t)
	repo := NewRepository(db, 0)
	// Gọi hai lần để chắc chắn khởi động lại backend không tạo dữ liệu trùng.
	for range 2 {
		if err := repo.Setup(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	var count, minID, maxID int
	if err := db.QueryRow(t.Context(), "SELECT count(*), min(id), max(id) FROM products").Scan(&count, &minID, &maxID); err != nil {
		t.Fatal(err)
	}
	if count != 1000 || minID != 1 || maxID != 1000 {
		t.Errorf("count, min, max = %d, %d, %d; want 1000, 1, 1000", count, minID, maxID)
	}

	got, err := repo.GetByID(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := Product{ID: 1, Name: "Sản phẩm Flash Sale #1", Description: "Mô tả của sản phẩm số 1", PriceVND: 999000, Stock: 38}
	if got != want {
		t.Errorf("GetByID(1) = %+v, want %+v", got, want)
	}

	if _, err := repo.GetByID(t.Context(), 1001); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetByID(1001) error = %v, want ErrNotFound", err)
	}
}

// Độ trễ phải áp dụng đúng một lần, cho cả id có và không tồn tại.
func TestRepositoryQueryDelay(t *testing.T) {
	db := newTestDB(t)
	if err := NewRepository(db, 0).Setup(t.Context()); err != nil {
		t.Fatal(err)
	}
	const delay = 200 * time.Millisecond
	repo := NewRepository(db, delay)

	for _, id := range []int64{1, 1001} {
		start := time.Now()
		_, err := repo.GetByID(t.Context(), id)
		elapsed := time.Since(start)
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		if elapsed < delay || elapsed >= 2*delay {
			t.Errorf("GetByID(%d) took %v, want about %v", id, elapsed, delay)
		}
	}
}

func TestRepositoryRespectsTimeout(t *testing.T) {
	db := newTestDB(t)
	if err := NewRepository(db, 0).Setup(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	_, err := NewRepository(db, 5*time.Second).GetByID(ctx, 1)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want DeadlineExceeded", err)
	}
}
