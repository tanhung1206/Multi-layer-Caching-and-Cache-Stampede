package product

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schemaSQL string

// Repository đọc sản phẩm trực tiếp từ PostgreSQL.
type Repository struct {
	db         *pgxpool.Pool
	queryDelay time.Duration
}

// NewRepository nhận queryDelay là thời gian cộng thêm vào mỗi truy vấn,
// để giả lập một database chậm.
func NewRepository(db *pgxpool.Pool, queryDelay time.Duration) *Repository {
	return &Repository{db: db, queryDelay: queryDelay}
}

// Setup tạo bảng products và seed dữ liệu nếu chưa có.
func (r *Repository) Setup(ctx context.Context) error {
	if _, err := r.db.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("set up products table: %w", err)
	}
	return nil
}

// pg_sleep chạy bên trong PostgreSQL nên kết nối bị giữ suốt thời gian chờ,
// giống một truy vấn chậm thật. Subquery này không phụ thuộc vào dòng nào của
// products nên chỉ chạy một lần, kể cả khi id không tồn tại.
const getByIDSQL = `
SELECT id, name, description, price_vnd, stock
FROM products
WHERE id = $1 AND (SELECT pg_sleep($2)) IS NOT NULL`

// GetByID trả về ErrNotFound nếu id không tồn tại.
func (r *Repository) GetByID(ctx context.Context, id int64) (Product, error) {
	var p Product
	err := r.db.QueryRow(ctx, getByIDSQL, id, r.queryDelay.Seconds()).
		Scan(&p.ID, &p.Name, &p.Description, &p.PriceVND, &p.Stock)
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("query product %d: %w", id, err)
	}
	return p, nil
}
