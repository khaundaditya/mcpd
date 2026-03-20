package middleware

import "net/http"

// Middleware is an HTTP middleware function.
type Middleware func(http.Handler) http.Handler

// Chain composes multiple middleware into a single middleware.
// Middleware are applied in order: the first in the list is the outermost wrapper.
//
//	chain := Chain(Recovery(), RequestID(), CORS(CORSConfig{}), BodyLimit(4<<20))
//	handler := chain(myHandler)
func Chain(mw ...Middleware) Middleware {
	return func(next http.Handler) http.Handler {
		for i := len(mw) - 1; i >= 0; i-- {
			next = mw[i](next)
		}
		return next
	}
}
