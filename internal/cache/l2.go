package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"cachestampede/internal/product"
)

// l2Timeout giới hạn mỗi thao tác Redis, để Redis bị treo không kéo theo cả request.
const l2Timeout = 500 * time.Millisecond

// L2 là cache trên Redis, lưu sản phẩm dạng JSON. Redis tự xóa key khi hết hạn.
type L2 struct {
	rdb    *redis.Client
	prefix string
	ttl    time.Duration
}

// NewL2 thêm prefix vào trước mọi key, để nhiều cache dùng chung một Redis mà
// không lẫn dữ liệu.
func NewL2(rdb *redis.Client, prefix string, ttl time.Duration) *L2 {
	return &L2{rdb: rdb, prefix: prefix, ttl: ttl}
}

// Get trả về false và lỗi nil khi cache miss. Lỗi khác nil nghĩa là Redis có sự cố.
func (c *L2) Get(ctx context.Context, key string) (product.Product, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, l2Timeout)
	defer cancel()

	data, err := c.rdb.Get(ctx, c.prefix+key).Bytes()
	if errors.Is(err, redis.Nil) {
		return product.Product{}, false, nil
	}
	if err != nil {
		return product.Product{}, false, fmt.Errorf("get %s: %w", key, err)
	}
	var p product.Product
	if err := json.Unmarshal(data, &p); err != nil {
		return product.Product{}, false, fmt.Errorf("decode %s: %w", key, err)
	}
	return p, true, nil
}

func (c *L2) Set(ctx context.Context, key string, p product.Product) error {
	ctx, cancel := context.WithTimeout(ctx, l2Timeout)
	defer cancel()

	data, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("encode %s: %w", key, err)
	}
	if err := c.rdb.Set(ctx, c.prefix+key, data, c.ttl).Err(); err != nil {
		return fmt.Errorf("set %s: %w", key, err)
	}
	return nil
}

// TTL trả về thời gian còn lại, và false nếu key không còn trong cache.
func (c *L2) TTL(ctx context.Context, key string) (time.Duration, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, l2Timeout)
	defer cancel()

	ttl, err := c.rdb.PTTL(ctx, c.prefix+key).Result()
	if err != nil {
		return 0, false, fmt.Errorf("pttl %s: %w", key, err)
	}
	// Redis trả số âm khi key không tồn tại.
	if ttl < 0 {
		return 0, false, nil
	}
	return ttl, true, nil
}
