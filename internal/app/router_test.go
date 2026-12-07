package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khanadnan10/orbit-hr-api/internal/app"
	"github.com/khanadnan10/orbit-hr-api/internal/middleware"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/metrics"
)

type stubChecker struct {
	err error
}

func (s stubChecker) Ping(context.Context) error {
	return s.err
}

func testRouter(db app.ReadinessChecker) http.Handler {
	return app.NewRouter(app.Dependencies{
		Config: config.Config{
			AppEnv:             "test",
			MaxBodyBytes:       1024,
			CORSAllowedOrigins: []string{"https://app.example.com"},
		},
		Logger:  logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo),
		DB:      db,
		Metrics: metrics.NewCollector(nil),
	})
}

func TestHealthAndReady(t *testing.T) {
	t.Run("health returns 200 and security headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		rec := httptest.NewRecorder()

		testRouter(stubChecker{}).ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("missing nosniff header")
		}
		if rec.Header().Get("Content-Security-Policy") == "" {
			t.Fatalf("missing Content-Security-Policy header")
		}
		if rec.Header().Get(middleware.RequestIDHeader) == "" {
			t.Fatalf("expected X-Request-Id header")
		}
	})

	t.Run("ready returns 200 when db is reachable", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ready", nil)
		req.Header.Set(middleware.RequestIDHeader, "req-123")
		rec := httptest.NewRecorder()

		testRouter(stubChecker{}).ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if rec.Header().Get(middleware.RequestIDHeader) != "req-123" {
			t.Fatalf("expected echoed request id req-123, got %q", rec.Header().Get(middleware.RequestIDHeader))
		}
	})

	t.Run("ready returns 503 error envelope when db fails", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ready", nil)
		rec := httptest.NewRecorder()

		testRouter(stubChecker{err: errors.New("connection refused")}).ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503, got %d", rec.Code)
		}

		var env httpx.ErrorEnvelope
		if err := json.NewDecoder(rec.Body).Decode(&env); err != nil {
			t.Fatalf("decode error envelope: %v", err)
		}
		if env.Error.Code != "DEPENDENCY_UNAVAILABLE" {
			t.Fatalf("expected DEPENDENCY_UNAVAILABLE, got %q", env.Error.Code)
		}
		if env.Error.RequestID == "" {
			t.Fatalf("expected non-empty request_id in error envelope")
		}
	})

	t.Run("CORS allows configured origin only", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/health", nil)
		req.Header.Set("Origin", "https://app.example.com")
		rec := httptest.NewRecorder()
		testRouter(stubChecker{}).ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Fatalf("expected 204, got %d", rec.Code)
		}
		if rec.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
			t.Fatalf("expected allowed origin header")
		}

		req2 := httptest.NewRequest(http.MethodOptions, "/health", nil)
		req2.Header.Set("Origin", "https://evil.example.com")
		rec2 := httptest.NewRecorder()
		testRouter(stubChecker{}).ServeHTTP(rec2, req2)

		if rec2.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("unexpected CORS header for disallowed origin")
		}
	})
}

func TestRecoverMiddleware(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	h := middleware.Chain(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("boom")
		}),
		middleware.RequestID,
		middleware.Recover(log),
	)

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	var env httpx.ErrorEnvelope
	if err := json.NewDecoder(rec.Body).Decode(&env); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if env.Error.Code != "INTERNAL_ERROR" {
		t.Fatalf("expected INTERNAL_ERROR, got %q", env.Error.Code)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	h := testRouter(stubChecker{})

	req1 := httptest.NewRequest(http.MethodGet, "/health", nil)
	h.ServeHTTP(httptest.NewRecorder(), req1)

	req2 := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req2)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /metrics, got %d", rec.Code)
	}
	if body := rec.Body.String(); !containsAll(body, "orbit_http_requests_total{class=\"2xx\"} 1", "orbit_http_request_duration_ms_count 1") {
		t.Fatalf("unexpected metrics body:\n%s", body)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !bytesContains(s, sub) {
			return false
		}
	}
	return true
}

func bytesContains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexStr(s, sub) >= 0)
}

func indexStr(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
