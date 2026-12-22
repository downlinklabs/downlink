package fetcher

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// HTTPRunnable serves handler on addr until the manager stops.
type HTTPRunnable struct {
	Addr    string
	Handler http.Handler
}

func (h *HTTPRunnable) Start(ctx context.Context) error {
	srv := &http.Server{Addr: h.Addr, Handler: h.Handler, ReadHeaderTimeout: 10 * time.Second}
	errs := make(chan error, 1)
	go func() { errs <- srv.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// NeedLeaderElection is false: the download API must serve on every replica.
func (h *HTTPRunnable) NeedLeaderElection() bool { return false }
