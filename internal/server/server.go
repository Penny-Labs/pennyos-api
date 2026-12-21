package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-logr/logr"
)

// Server owns the PennyOS HTTP server and its routes.
type Server struct {
	httpServer *http.Server
	logger     logr.Logger
}

// New configures a server to listen on addr when Run is called.
func New(addr string, logger logr.Logger, checkReady func(context.Context) error, api http.Handler) *Server {
	router := newRouter(checkReady)
	router.Mount("/v1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if api == nil || checkReady == nil || checkReady(ctx) != nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("{\"code\":\"unavailable\"}\n"))
			return
		}
		api.ServeHTTP(w, r)
	}))
	return &Server{
		httpServer: &http.Server{
			Addr:              addr,
			Handler:           router,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       30 * time.Second,
			IdleTimeout:       90 * time.Second,
		},
		logger: logger.WithName("http").WithValues("addr", addr),
	}
}

// Run serves HTTP and shuts down gracefully when ctx is canceled.
func (s *Server) Run(ctx context.Context) error {
	s.logger.Info("starting HTTP server")
	serverDone := make(chan error, 1)
	go func() {
		serverDone <- s.httpServer.ListenAndServe()
	}()

	var serveErr error
	select {
	case serveErr = <-serverDone:
	case <-ctx.Done():
		s.logger.Info("shutting down HTTP server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shut down HTTP server: %w", err)
		}
		serveErr = <-serverDone
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}
