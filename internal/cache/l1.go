// Package cache triển khai cache hai tầng cho sản phẩm:
// L1 trong bộ nhớ, L2 trên Redis.
package cache

import (
	"sync"
	"time"

	"cachestampede/internal/product"
)

// L1 là cache trong bộ nhớ của backend, nhiều goroutine dùng cùng lúc được.
//
// Entry hết hạn không bị xóa mà được ghi đè ở lần nạp sau. Chỉ sản phẩm có thật
// mới được cache nên L1 không bao giờ vượt quá số sản phẩm (1.000).
type L1 struct {
	ttl     time.Duration
	mu      sync.RWMutex
	entries map[string]l1Entry
}

type l1Entry struct {
	product   product.Product
	expiresAt time.Time
}

func NewL1(ttl time.Duration) *L1 {
	return &L1{ttl: ttl, entries: make(map[string]l1Entry)}
}

// Get trả về false nếu không có hoặc đã hết hạn.
func (c *L1) Get(key string) (product.Product, bool) {
	entry, ok := c.lookup(key)
	return entry.product, ok
}

func (c *L1) Set(key string, p product.Product) {
	entry := l1Entry{product: p, expiresAt: time.Now().Add(c.ttl)}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = entry
}

// TTL trả về thời gian còn lại, và false nếu key không còn trong cache.
func (c *L1) TTL(key string) (time.Duration, bool) {
	entry, ok := c.lookup(key)
	if !ok {
		return 0, false
	}
	return time.Until(entry.expiresAt), true
}

func (c *L1) lookup(key string) (l1Entry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[key]
	if !ok || !time.Now().Before(entry.expiresAt) {
		return l1Entry{}, false
	}
	return entry, true
}
