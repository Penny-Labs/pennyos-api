package health

import (
	"context"
	"io"
	"net/http"
	"time"
)

const plainText = "text/plain; charset=utf-8"

// Liveness reports that the HTTP server can respond.
func Liveness(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", plainText)
	_, _ = io.WriteString(w, "OK")
}

// Readiness reports whether the configured dependency check passes.
func Readiness(checkReady func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", plainText)
		if checkReady != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if checkReady(ctx) == nil {
				_, _ = io.WriteString(w, "OK")
				return
			}
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "NOT READY")
	}
}
