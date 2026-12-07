package config_test

import (
	"log/slog"
	"testing"

	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
)

func TestLoadValid(t *testing.T) {
	t.Setenv("APP_ENV", "staging")
	t.Setenv("HTTP_ADDR", ":9090")
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db")
	t.Setenv("DATABASE_MAX_CONNS", "20")
	t.Setenv("DATABASE_MIN_CONNS", "5")
	t.Setenv("ACCESS_TOKEN_SIGNING_KEY", "staging-signing-key-must-be-at-least-32-chars")
	t.Setenv("REFRESH_TOKEN_PEPPER", "staging-refresh-pepper-must-be-at-least-32-chars")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://app.example.com, https://admin.example.com")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if cfg.AppEnv != "staging" || cfg.HTTPAddr != ":9090" {
		t.Fatalf("unexpected env/addr: %+v", cfg)
	}
	if cfg.DatabaseMaxConns != 20 || cfg.DatabaseMinConns != 5 {
		t.Fatalf("unexpected pool config: max=%d min=%d", cfg.DatabaseMaxConns, cfg.DatabaseMinConns)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Fatalf("expected debug log level, got %v", cfg.LogLevel)
	}
	if len(cfg.CORSAllowedOrigins) != 2 {
		t.Fatalf("expected 2 CORS origins, got %v", cfg.CORSAllowedOrigins)
	}
}

func TestLoadValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{
			name: "missing database url",
			env:  map[string]string{"DATABASE_URL": ""},
		},
		{
			name: "invalid app env",
			env:  map[string]string{"DATABASE_URL": "postgres://localhost/db", "APP_ENV": "invalid"},
		},
		{
			name: "min conns exceeds max conns",
			env:  map[string]string{"DATABASE_URL": "postgres://localhost/db", "DATABASE_MAX_CONNS": "2", "DATABASE_MIN_CONNS": "5"},
		},
		{
			name: "invalid log level",
			env:  map[string]string{"DATABASE_URL": "postgres://localhost/db", "LOG_LEVEL": "trace"},
		},
		{
			name: "missing signing key in production",
			env:  map[string]string{"DATABASE_URL": "postgres://localhost/db", "APP_ENV": "production"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if _, err := config.Load(); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
