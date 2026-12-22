package fetcher

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-logr/logr"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

// Histories looks up the prepared revisions of a SyntheticTest. It returns nil for an unknown test.
type Histories interface {
	History(ctx context.Context, namespace, name string) ([]downlinkv1alpha1.SourceRevision, error)
}

// Server serves prepared archives to runs that present a valid download token.
type Server struct {
	Store     *Store
	Signer    *Signer
	Histories Histories
	Log       logr.Logger
	Ready     func() bool
	Metrics   *Metrics
}

// Handler returns the download API, health and readiness endpoints.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/artifacts/{namespace}/{name}/{file}", s.serveArtifact)
	mux.HandleFunc("HEAD /v1/artifacts/{namespace}/{name}/{file}", s.serveArtifact)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if s.Ready != nil && !s.Ready() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return s.accessLog(mux)
}

func (s *Server) serveArtifact(w http.ResponseWriter, r *http.Request) {
	namespace, name := r.PathValue("namespace"), r.PathValue("name")
	revision, ok := strings.CutSuffix(r.PathValue("file"), ".tar.gz")
	if !ok || !s.Signer.Verify(namespace, name, revision, r.URL.Query().Get("token")) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	digest, ok := s.heldDigest(r.Context(), namespace, name, revision)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f, size, err := s.Store.Open(digest)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "no-store")
	if raw, err := hex.DecodeString(strings.TrimPrefix(digest, "sha256:")); err == nil {
		w.Header().Set("Digest", "sha-256="+base64.StdEncoding.EncodeToString(raw))
	}
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (s *Server) heldDigest(ctx context.Context, namespace, name, revision string) (string, bool) {
	history, err := s.Histories.History(ctx, namespace, name)
	if err != nil {
		return "", false
	}
	for _, entry := range history {
		if entry.Revision == revision {
			return entry.Digest, true
		}
	}
	return "", false
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		if strings.HasPrefix(r.URL.Path, "/v1/artifacts/") {
			s.Metrics.Download(rec.status)
		}
		s.Log.V(1).Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"bytes", rec.bytes, "duration", time.Since(start).String())
	})
}
