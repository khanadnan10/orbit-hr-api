package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds validated application configuration loaded from environment variables.
type Config struct {
	AppEnv                string
	HTTPAddr              string
	DatabaseURL           string
	DatabaseMaxConns      int32
	DatabaseMinConns      int32
	AccessTokenSigningKey string
	AccessTokenIssuer     string
	AccessTokenAudience   string
	AccessTokenTTL        time.Duration
	RefreshTokenTTL       time.Duration
	RefreshTokenPepper    string
	LogLevel              slog.Level
	CORSAllowedOrigins    []string
	R2AccountID           string
	R2AccessKeyID         string
	R2SecretAccessKey     string
	R2Bucket              string
	ReadTimeout           time.Duration
	WriteTimeout          time.Duration
	IdleTimeout           time.Duration
	ShutdownTimeout       time.Duration
	MaxBodyBytes          int64
}

// Load reads configuration from environment variables and validates required values.
func Load() (Config, error) {
	cfg := Config{
		AppEnv:                getEnv("APP_ENV", "local"),
		HTTPAddr:              getEnv("HTTP_ADDR", ":8080"),
		DatabaseURL:           strings.TrimSpace(os.Getenv("DATABASE_URL")),
		DatabaseMaxConns:      10,
		DatabaseMinConns:      2,
		AccessTokenSigningKey: strings.TrimSpace(os.Getenv("ACCESS_TOKEN_SIGNING_KEY")),
		AccessTokenIssuer:     getEnv("ACCESS_TOKEN_ISSUER", "orbit-hr-api"),
		AccessTokenAudience:   getEnv("ACCESS_TOKEN_AUDIENCE", "orbit-hr-clients"),
		AccessTokenTTL:        15 * time.Minute,
		RefreshTokenTTL:       30 * 24 * time.Hour,
		RefreshTokenPepper:    strings.TrimSpace(os.Getenv("REFRESH_TOKEN_PEPPER")),
		LogLevel:              slog.LevelInfo,
		R2AccountID:           strings.TrimSpace(os.Getenv("R2_ACCOUNT_ID")),
		R2AccessKeyID:         strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID")),
		R2SecretAccessKey:     strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY")),
		R2Bucket:              strings.TrimSpace(os.Getenv("R2_BUCKET")),
		ReadTimeout:           10 * time.Second,
		WriteTimeout:          15 * time.Second,
		IdleTimeout:           60 * time.Second,
		ShutdownTimeout:       15 * time.Second,
		MaxBodyBytes:          6 << 20, // 6 MiB (allows 5 MiB multipart document uploads)
	}

	switch cfg.AppEnv {
	case "local", "test", "staging", "production":
	default:
		return Config{}, fmt.Errorf("invalid APP_ENV %q: must be local, test, staging, or production", cfg.AppEnv)
	}

	if cfg.HTTPAddr == "" {
		return Config{}, fmt.Errorf("HTTP_ADDR must not be empty")
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	if cfg.AppEnv == "staging" || cfg.AppEnv == "production" {
		if len(cfg.AccessTokenSigningKey) < 32 {
			return Config{}, fmt.Errorf("ACCESS_TOKEN_SIGNING_KEY must be at least 32 characters in %s", cfg.AppEnv)
		}
		if len(cfg.RefreshTokenPepper) < 32 {
			return Config{}, fmt.Errorf("REFRESH_TOKEN_PEPPER must be at least 32 characters in %s", cfg.AppEnv)
		}
	} else {
		if cfg.AccessTokenSigningKey == "" {
			cfg.AccessTokenSigningKey = "local-dev-only-signing-key-change-me-32b"
		}
		if cfg.RefreshTokenPepper == "" {
			cfg.RefreshTokenPepper = "local-dev-only-refresh-pepper-change-me"
		}
	}

	if v := strings.TrimSpace(os.Getenv("DATABASE_MAX_CONNS")); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("invalid DATABASE_MAX_CONNS %q", v)
		}
		cfg.DatabaseMaxConns = int32(n)
	}

	if v := strings.TrimSpace(os.Getenv("DATABASE_MIN_CONNS")); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("invalid DATABASE_MIN_CONNS %q", v)
		}
		cfg.DatabaseMinConns = int32(n)
	}

	if cfg.DatabaseMinConns > cfg.DatabaseMaxConns {
		return Config{}, fmt.Errorf("DATABASE_MIN_CONNS (%d) cannot exceed DATABASE_MAX_CONNS (%d)", cfg.DatabaseMinConns, cfg.DatabaseMaxConns)
	}

	if v := strings.TrimSpace(os.Getenv("LOG_LEVEL")); v != "" {
		lvl, err := parseLogLevel(v)
		if err != nil {
			return Config{}, err
		}
		cfg.LogLevel = lvl
	}

	if v := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS")); v != "" {
		for _, origin := range strings.Split(v, ",") {
			trimmed := strings.TrimSpace(origin)
			if trimmed != "" {
				cfg.CORSAllowedOrigins = append(cfg.CORSAllowedOrigins, trimmed)
			}
		}
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(raw) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid LOG_LEVEL %q: must be debug, info, warn, or error", raw)
	}
}
