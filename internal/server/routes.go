package server

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/penny-labs/pennyos-api/internal/handlers/health"
)

func newRouter(checkReady func(context.Context) error) http.Handler {
	router := chi.NewRouter()
	router.Get("/healthz", health.Liveness)
	router.Get("/readyz", health.Readiness(checkReady))
	return router
}
