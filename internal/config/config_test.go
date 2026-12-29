package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	const db, redis = "postgres://x", "redis://x"
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "all set",
			env:  map[string]string{"PORT": "9000", "DATABASE_URL": db, "REDIS_URL": redis, "DB_QUERY_DELAY": "200ms", "L1_TTL": "1s", "L2_TTL": "3s", "CACHE_MODE": "treatment", "RESULTS_DIR": "/results"},
			want: Config{Port: "9000", CacheMode: "treatment", ResultsDir: "/results", DatabaseURL: db, RedisURL: redis, DBQueryDelay: 200 * time.Millisecond, L1TTL: time.Second, L2TTL: 3 * time.Second},
		},
		{
			name: "defaults",
			env:  map[string]string{"DATABASE_URL": db, "REDIS_URL": redis},
			want: Config{Port: "8080", CacheMode: "baseline", ResultsDir: "results", DatabaseURL: db, RedisURL: redis, DBQueryDelay: 50 * time.Millisecond, L1TTL: 2 * time.Second, L2TTL: 5 * time.Second},
		},
		{
			name: "zero delay",
			env:  map[string]string{"DATABASE_URL": db, "REDIS_URL": redis, "DB_QUERY_DELAY": "0"},
			want: Config{Port: "8080", CacheMode: "baseline", ResultsDir: "results", DatabaseURL: db, RedisURL: redis, L1TTL: 2 * time.Second, L2TTL: 5 * time.Second},
		},
		{name: "missing database url", env: map[string]string{"REDIS_URL": redis}, wantErr: true},
		{name: "missing redis url", env: map[string]string{"DATABASE_URL": db}, wantErr: true},
		{name: "delay without unit", env: map[string]string{"DATABASE_URL": db, "REDIS_URL": redis, "DB_QUERY_DELAY": "50"}, wantErr: true},
		{name: "negative delay", env: map[string]string{"DATABASE_URL": db, "REDIS_URL": redis, "DB_QUERY_DELAY": "-1ms"}, wantErr: true},
		{name: "delay too long", env: map[string]string{"DATABASE_URL": db, "REDIS_URL": redis, "DB_QUERY_DELAY": "3s"}, wantErr: true},
		{name: "zero l1 ttl", env: map[string]string{"DATABASE_URL": db, "REDIS_URL": redis, "L1_TTL": "0"}, wantErr: true},
		{name: "zero l2 ttl", env: map[string]string{"DATABASE_URL": db, "REDIS_URL": redis, "L2_TTL": "0"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, key := range []string{"PORT", "DATABASE_URL", "REDIS_URL", "DB_QUERY_DELAY", "L1_TTL", "L2_TTL", "CACHE_MODE", "RESULTS_DIR"} {
				t.Setenv(key, tt.env[key])
			}
			got, err := Load()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
