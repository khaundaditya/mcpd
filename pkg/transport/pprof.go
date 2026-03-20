package transport

import (
	"net/http"
	"net/http/pprof"
)

// WithPprof mounts the Go pprof HTTP handlers at the given path prefix
// (typically "/debug/pprof"). This enables runtime profiling endpoints
// for heap, goroutine, CPU, mutex, and block profiles.
//
// WARNING: pprof endpoints expose sensitive runtime data. Do NOT enable
// in production without proper access controls (e.g. bind to localhost,
// require auth, or serve on a separate internal port).
//
// Available endpoints when mounted at "/debug/pprof":
//
//	GET /debug/pprof/           — index page
//	GET /debug/pprof/heap       — heap profile
//	GET /debug/pprof/goroutine  — goroutine stacks
//	GET /debug/pprof/allocs     — allocation profile
//	GET /debug/pprof/block      — block profile
//	GET /debug/pprof/mutex      — mutex contention profile
//	GET /debug/pprof/profile    — CPU profile (30s default)
//	GET /debug/pprof/trace      — execution trace
//	GET /debug/pprof/threadcreate — thread creation profile
//
// Usage:
//
//	transport := NewHTTPTransport(handler,
//	    WithAddress(":8080"),
//	    WithPprof("/debug/pprof"),
//	)
func WithPprof(pathPrefix string) HTTPOption {
	return func(t *HTTPTransport) {
		t.pprofPrefix = pathPrefix
	}
}

// mountPprof registers pprof handlers on the mux.
// Called during Start() if pprofPrefix is configured.
func (t *HTTPTransport) mountPprof() {
	if t.pprofPrefix == "" {
		return
	}
	prefix := t.pprofPrefix

	t.mux.HandleFunc(prefix+"/", pprof.Index)
	t.mux.HandleFunc(prefix+"/cmdline", pprof.Cmdline)
	t.mux.HandleFunc(prefix+"/profile", pprof.Profile)
	t.mux.HandleFunc(prefix+"/symbol", pprof.Symbol)
	t.mux.HandleFunc(prefix+"/trace", pprof.Trace)

	// Named profiles
	for _, name := range []string{
		"heap", "goroutine", "allocs", "block",
		"mutex", "threadcreate",
	} {
		t.mux.Handle(prefix+"/"+name, pprof.Handler(name))
	}
}

// NewPprofMux creates a standalone http.ServeMux with pprof handlers.
// Use this when pprof should be served on a separate port for security.
//
// Example:
//
//	pprofMux := transport.NewPprofMux()
//	go http.ListenAndServe("localhost:6060", pprofMux)
func NewPprofMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	for _, name := range []string{
		"heap", "goroutine", "allocs", "block",
		"mutex", "threadcreate",
	} {
		mux.Handle("/debug/pprof/"+name, pprof.Handler(name))
	}
	return mux
}
