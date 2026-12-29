// Package config đọc cấu hình của server từ environment variables.
package config

import (
	"fmt"
	"os"
	"time"
)

// maxDBQueryDelay giữ độ trễ giả lập thấp hơn nhiều so với timeout của request.
const maxDBQueryDelay = 2 * time.Second

// TTL phải lớn hơn 0: với Redis, TTL bằng 0 nghĩa là không bao giờ hết hạn.
const (
	minTTL = 10 * time.Millisecond
	maxTTL = time.Hour
)

type Config struct {
	Port        string // cổng HTTP server lắng nghe
	DatabaseURL string // ví dụ: postgres://user:pass@host:5432/db?sslmode=disable
	RedisURL    string // ví dụ: redis://host:6379/0
	CacheMode   string // "baseline" hoặc "treatment"
	ResultsDir  string // thư mục kết quả benchmark để dashboard hiển thị

	DBQueryDelay time.Duration // độ trễ giả lập cho mỗi truy vấn sản phẩm
	L1TTL        time.Duration // thời gian sống của cache trong bộ nhớ
	L2TTL        time.Duration // thời gian sống của cache trên Redis
}

// Load báo lỗi khi thiếu biến bắt buộc, thay vì âm thầm dùng giá trị mặc định
// rồi kết nối nhầm chỗ.
func Load() (Config, error) {
	cfg := Config{
		Port:        os.Getenv("PORT"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		RedisURL:    os.Getenv("REDIS_URL"),
		CacheMode:   os.Getenv("CACHE_MODE"),
		ResultsDir:  os.Getenv("RESULTS_DIR"),
	}
	if cfg.ResultsDir == "" {
		cfg.ResultsDir = "results"
	}
	if cfg.CacheMode == "" {
		cfg.CacheMode = "baseline"
	}
	if cfg.Port == "" {
		cfg.Port = "8080"
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("missing required environment variable DATABASE_URL")
	}
	if cfg.RedisURL == "" {
		return Config{}, fmt.Errorf("missing required environment variable REDIS_URL")
	}

	var err error
	if cfg.DBQueryDelay, err = duration("DB_QUERY_DELAY", 50*time.Millisecond, 0, maxDBQueryDelay); err != nil {
		return Config{}, err
	}
	if cfg.L1TTL, err = duration("L1_TTL", 2*time.Second, minTTL, maxTTL); err != nil {
		return Config{}, err
	}
	if cfg.L2TTL, err = duration("L2_TTL", 5*time.Second, minTTL, maxTTL); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// duration đọc biến name dạng "50ms", "2s"; dùng def nếu biến trống.
func duration(name string, def, min, max time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return def, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", name, err)
	}
	if d < min || d > max {
		return 0, fmt.Errorf("%s must be between %v and %v, got %v", name, min, max, d)
	}
	return d, nil
}
