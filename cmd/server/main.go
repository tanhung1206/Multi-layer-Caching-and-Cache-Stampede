package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"cachestampede/internal/cache"
	"cachestampede/internal/config"
	"cachestampede/internal/dashboard"
	"cachestampede/internal/health"
	"cachestampede/internal/product"
	"cachestampede/internal/web"
)

const (
	startupTimeout  = 10 * time.Second
	healthTimeout   = 2 * time.Second
	productTimeout  = 5 * time.Second
	shutdownTimeout = 10 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// ctx bị hủy khi nhận Ctrl+C hoặc tín hiệu dừng từ Docker.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startupCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("create postgres pool: %w", err)
	}
	defer db.Close()
	// pgxpool.New chưa chắc đã mở kết nối, nên phải Ping để biết kết nối được thật.
	if err := db.Ping(startupCtx); err != nil {
		return fmt.Errorf("ping postgres: %w", err)
	}
	slog.Info("connected to postgres", "max_conns", db.Config().MaxConns)

	products := product.NewRepository(db, cfg.DBQueryDelay)
	if err := products.Setup(startupCtx); err != nil {
		return err
	}
	slog.Info("products table ready", "query_delay", cfg.DBQueryDelay)

	redisOpts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("parse REDIS_URL: %w", err)
	}
	// Mặc định go-redis bỏ qua deadline của context khi đọc/ghi; bật lên để
	// healthTimeout có hiệu lực.
	redisOpts.ContextTimeoutEnabled = true
	// Mặc định thử kết nối 5 lần. Redis chỉ là cache, nên khi nó chết thì báo lỗi
	// ngay để chuyển sang database.
	redisOpts.DialerRetries = 1
	rdb := redis.NewClient(redisOpts)
	defer rdb.Close()
	pingRedis := func(ctx context.Context) error { return rdb.Ping(ctx).Err() }
	if err := pingRedis(startupCtx); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	slog.Info("connected to redis", "pool_size", rdb.Options().PoolSize)

	mode, err := cache.ParseMode(cfg.CacheMode)
	if err != nil {
		return fmt.Errorf("invalid CACHE_MODE: %w", err)
	}
	cached := cache.NewService(cache.NewL1(cfg.L1TTL), cache.NewL2(rdb, "", cfg.L2TTL), products, mode)
	slog.Info("cache ready", "mode", mode, "l1_ttl", cfg.L1TTL, "l2_ttl", cfg.L2TTL)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health.Handler(map[string]health.Check{
		"postgres": db.Ping,
		"redis":    pingRedis,
	}, healthTimeout))
	mux.HandleFunc("GET /api/products/{id}", product.Handler(cached, productTimeout))
	mux.HandleFunc("GET /api/products/{id}/cache", cached.StatusHandler)
	mux.HandleFunc("GET /api/metrics", cached.MetricsHandler)
	mux.HandleFunc("PUT /api/mode", cached.SetModeHandler)
	// Cấu hình thật backend đang dùng, để benchmark ghi lại cùng kết quả.
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, _ *http.Request) {
		web.WriteJSON(w, http.StatusOK, map[string]any{
			"mode":              cached.Mode(),
			"l1_ttl_ms":         cfg.L1TTL.Milliseconds(),
			"l2_ttl_ms":         cfg.L2TTL.Milliseconds(),
			"db_query_delay_ms": cfg.DBQueryDelay.Milliseconds(),
			"db_max_conns":      db.Config().MaxConns,
			"redis_pool_size":   rdb.Options().PoolSize,
			"go_version":        runtime.Version(),
		})
	})

	// Mỗi thí nghiệm trên dashboard có cache riêng, chỉ dùng chung kết nối.
	experiments := dashboard.NewExperiments(func(p dashboard.Params) *cache.Service {
		prefix := fmt.Sprintf("demo:%d:", time.Now().UnixNano())
		return cache.NewService(cache.NewL1(p.L1TTL()), cache.NewL2(rdb, prefix, p.L2TTL()), product.NewRepository(db, p.DBDelay()), p.Mode)
	})
	mux.HandleFunc("GET /api/experiments", experiments.StatusHandler)
	mux.HandleFunc("POST /api/experiments", experiments.RunHandler)
	mux.HandleFunc("GET /api/benchmark", dashboard.BenchmarkHandler(cfg.ResultsDir))
	mux.Handle("GET /", dashboard.StaticHandler())

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.Info("http server listening", "addr", srv.Addr)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		slog.Info("shutting down")
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}
