package cache

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"cachestampede/internal/product"
)

// synctest dùng đồng hồ giả nên test TTL chính xác mà không phải chờ thật.
func TestL1Expiration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewL1(2 * time.Second)
		if _, ok := c.Get("k"); ok {
			t.Error("empty cache must miss")
		}

		want := product.Product{ID: 1, Name: "Test"}
		c.Set("k", want)
		time.Sleep(2*time.Second - time.Nanosecond)
		if got, ok := c.Get("k"); !ok || got != want {
			t.Errorf("just before TTL: Get = %+v, %v; want hit", got, ok)
		}
		if ttl, ok := c.TTL("k"); !ok || ttl != time.Nanosecond {
			t.Errorf("TTL = %v, %v; want 1ns, true", ttl, ok)
		}

		time.Sleep(time.Nanosecond)
		if _, ok := c.Get("k"); ok {
			t.Error("at TTL: want miss")
		}
		if _, ok := c.TTL("k"); ok {
			t.Error("at TTL: TTL must report not cached")
		}

		c.Set("k", want)
		if _, ok := c.Get("k"); !ok {
			t.Error("after refill: want hit")
		}
	})
}

// Có ý nghĩa khi chạy với -race: đọc và ghi cùng lúc không được tranh chấp dữ liệu.
func TestL1Concurrent(t *testing.T) {
	c := NewL1(time.Minute)
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			key := cacheKey(int64(i % 5))
			for range 100 {
				c.Set(key, product.Product{ID: int64(i % 5)})
				if p, ok := c.Get(key); !ok || p.ID != int64(i%5) {
					t.Errorf("Get(%s) = %+v, %v", key, p, ok)
				}
				c.TTL(key)
			}
		})
	}
	wg.Wait()
}
