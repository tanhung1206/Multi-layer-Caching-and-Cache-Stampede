// Package product đọc sản phẩm từ PostgreSQL và trả về qua HTTP.
package product

import "errors"

// ErrNotFound được trả về khi không có sản phẩm với id yêu cầu.
var ErrNotFound = errors.New("product not found")

type Product struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	PriceVND    int64  `json:"price_vnd"`
	Stock       int    `json:"stock"`
}

// Source cho biết sản phẩm được lấy từ đâu.
type Source string

const (
	SourceL1 Source = "L1" // bộ nhớ của backend
	SourceL2 Source = "L2" // Redis
	SourceDB Source = "DB" // PostgreSQL

	// SourceShared: dùng chung kết quả của một request khác nhờ Singleflight.
	// Đây không phải cache hit.
	SourceShared Source = "SHARED"
)
