package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ─── Middleware Chain Benchmarks ─────────────────────────────────────────────

var benchHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"ok"}]}}`))
})

func BenchmarkChain_Single(b *testing.B) {
	handler := Chain(RequestID())(benchHandler)
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
	}
}

func BenchmarkChain_Full(b *testing.B) {
	handler := Chain(
		Recovery(),
		RequestID(),
		CORS(DefaultCORSConfig()),
		BodyLimit(4<<20),
		ContentType("application/json"),
	)(benchHandler)

	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}`))
	req.Header.Set("Content-Type", "application/json")

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
	}
}

func BenchmarkRecovery(b *testing.B) {
	handler := Recovery()(benchHandler)
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
	}
}

func BenchmarkRequestID_Middleware(b *testing.B) {
	handler := RequestID()(benchHandler)
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
	}
}

func BenchmarkCORS(b *testing.B) {
	cfg := CORSConfig{
		AllowedOrigins: []string{"https://example.com"},
		AllowedMethods: []string{"GET", "POST"},
		AllowedHeaders: []string{"Content-Type", "Authorization"},
	}
	handler := CORS(cfg)(benchHandler)
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Origin", "https://example.com")

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
	}
}

func BenchmarkBodyLimit(b *testing.B) {
	handler := BodyLimit(4 << 20)(benchHandler)
	body := strings.NewReader(`{"jsonrpc":"2.0","id":1}`)
	req := httptest.NewRequest(http.MethodPost, "/mcp", body)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
	}
}

// ─── Parallel ───────────────────────────────────────────────────────────────

func BenchmarkChain_Full_Parallel(b *testing.B) {
	handler := Chain(
		Recovery(),
		RequestID(),
		CORS(DefaultCORSConfig()),
		BodyLimit(4<<20),
		ContentType("application/json"),
	)(benchHandler)

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
		}
	})
}
