package observability

import (
	"net/http"
	"strconv"
	"time"
)

// MetricsMiddleware returns HTTP middleware that records request, latency, and
// error metrics on every HTTP request. The metrics are recorded using the
// zero-dependency Metrics collector.
func MetricsMiddleware(m *Metrics) func(http.Handler) http.Handler {
	requestsTotal := m.Counter("mcpd_http_requests_total", "Total HTTP requests")
	requestDuration := m.Histogram("mcpd_http_request_duration_seconds",
		"HTTP request duration in seconds", DefaultHTTPBuckets)
	requestsInFlight := m.Gauge("mcpd_http_requests_in_flight", "Current in-flight HTTP requests")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			labels := map[string]string{
				"method": r.Method,
				"path":   r.URL.Path,
			}

			requestsInFlight.Inc(labels)
			defer requestsInFlight.Dec(labels)

			// Wrap the response writer to capture the status code
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(sw, r)

			duration := time.Since(start)

			statusLabels := map[string]string{
				"method": r.Method,
				"path":   r.URL.Path,
				"status": strconv.Itoa(sw.status),
			}

			requestsTotal.Inc(statusLabels)
			requestDuration.ObserveDuration(labels, duration)
		})
	}
}

// statusWriter wraps http.ResponseWriter to capture the status code.
type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (sw *statusWriter) WriteHeader(code int) {
	if !sw.wroteHeader {
		sw.status = code
		sw.wroteHeader = true
	}
	sw.ResponseWriter.WriteHeader(code)
}

func (sw *statusWriter) Write(b []byte) (int, error) {
	if !sw.wroteHeader {
		sw.wroteHeader = true
	}
	return sw.ResponseWriter.Write(b)
}

// Unwrap supports http.ResponseController and middleware that need the
// underlying ResponseWriter (e.g. Flusher for SSE).
func (sw *statusWriter) Unwrap() http.ResponseWriter {
	return sw.ResponseWriter
}
