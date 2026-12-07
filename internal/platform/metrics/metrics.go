package metrics

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Collector tracks lightweight in-process HTTP and DB metrics without external dependencies.
type Collector struct {
	req2xx        atomic.Int64
	req4xx        atomic.Int64
	req5xx        atomic.Int64
	durationMsSum atomic.Int64
	reqTotal      atomic.Int64
	pool          *pgxpool.Pool
}

func NewCollector(pool *pgxpool.Pool) *Collector {
	return &Collector{pool: pool}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Middleware records request counts and durations.
func (c *Collector) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)

		durMs := time.Since(start).Milliseconds()
		c.reqTotal.Add(1)
		c.durationMsSum.Add(durMs)
		switch {
		case sw.status >= 500:
			c.req5xx.Add(1)
		case sw.status >= 400:
			c.req4xx.Add(1)
		default:
			c.req2xx.Add(1)
		}
	})
}

// Handler serves metrics in Prometheus text exposition format.
func (c *Collector) Handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	fmt.Fprintf(w, "# TYPE orbit_http_requests_total counter\n")
	fmt.Fprintf(w, "orbit_http_requests_total{class=\"2xx\"} %d\n", c.req2xx.Load())
	fmt.Fprintf(w, "orbit_http_requests_total{class=\"4xx\"} %d\n", c.req4xx.Load())
	fmt.Fprintf(w, "orbit_http_requests_total{class=\"5xx\"} %d\n", c.req5xx.Load())
	fmt.Fprintf(w, "# TYPE orbit_http_request_duration_ms_sum counter\n")
	fmt.Fprintf(w, "orbit_http_request_duration_ms_sum %d\n", c.durationMsSum.Load())
	fmt.Fprintf(w, "# TYPE orbit_http_request_duration_ms_count counter\n")
	fmt.Fprintf(w, "orbit_http_request_duration_ms_count %d\n", c.reqTotal.Load())

	if c.pool != nil {
		st := c.pool.Stat()
		fmt.Fprintf(w, "# TYPE orbit_db_pool_conns gauge\n")
		fmt.Fprintf(w, "orbit_db_pool_conns{state=\"acquired\"} %d\n", st.AcquiredConns())
		fmt.Fprintf(w, "orbit_db_pool_conns{state=\"idle\"} %d\n", st.IdleConns())
		fmt.Fprintf(w, "orbit_db_pool_conns{state=\"total\"} %d\n", st.TotalConns())
		fmt.Fprintf(w, "orbit_db_pool_conns{state=\"max\"} %d\n", st.MaxConns())

		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		var pending, failed int64
		_ = c.pool.QueryRow(ctx, `SELECT
			COUNT(*) FILTER (WHERE status = 'pending'),
			COUNT(*) FILTER (WHERE status = 'failed')
			FROM outbox_events`).Scan(&pending, &failed)
		fmt.Fprintf(w, "# TYPE orbit_outbox_events gauge\n")
		fmt.Fprintf(w, "orbit_outbox_events{status=\"pending\"} %d\n", pending)
		fmt.Fprintf(w, "orbit_outbox_events{status=\"failed\"} %d\n", failed)
	}
}
