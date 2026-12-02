package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/downlinklabs/downlink/operator/pkg/builder"
)

// Server is the HTTP API server. It implements controller-runtime's Runnable
// so it can be registered with a manager via mgr.Add.
type Server struct {
	addr      string
	apiKey    string
	clusterID string
	store     Store
	client    client.Client
	scheme    *runtime.Scheme
	builder   builder.WorkflowBuilder
}

// NewServer constructs a Server.
func NewServer(addr, apiKey, clusterID string, store Store, c client.Client, scheme *runtime.Scheme, b builder.WorkflowBuilder) *Server {
	return &Server{
		addr:      addr,
		apiKey:    apiKey,
		clusterID: clusterID,
		store:     store,
		client:    c,
		scheme:    scheme,
		builder:   b,
	}
}

// NeedLeaderElection returns false — the API server is stateless and all
// replicas can safely serve read traffic simultaneously.
func (s *Server) NeedLeaderElection() bool { return false }

// RouterForTest builds and returns the chi router without starting a listener.
// Used in unit tests via net/http/httptest.
func (s *Server) RouterForTest() http.Handler {
	return s.buildRouter()
}

func (s *Server) buildRouter() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	r.Group(func(r chi.Router) {
		r.Use(s.authMiddleware)

		th := NewTestsHandler(s.store, s.clusterID)
		r.Get("/api/v1/tests", th.List)
		r.Get("/api/v1/tests/{namespace}/{name}", th.Get)

		rh := NewRunsHandler(s.store, s.client, s.scheme, s.builder, s.clusterID)
		r.Get("/api/v1/tests/{namespace}/{name}/runs", rh.List)
		r.Get("/api/v1/runs/{namespace}/{name}", rh.Get)
		r.Post("/api/v1/tests/{namespace}/{name}/trigger", rh.Trigger)
	})

	return r
}

// Start builds the router, starts the HTTP server, and blocks until ctx is cancelled.
func (s *Server) Start(ctx context.Context) error {
	srv := &http.Server{Addr: s.addr, Handler: s.buildRouter()}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		return srv.Shutdown(context.Background()) //nolint:contextcheck
	case err := <-errCh:
		return err
	}
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		token, found := strings.CutPrefix(auth, "Bearer ")
		if !found || token != s.apiKey {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(ErrorResponse{Error: "unauthorized", Code: "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}
