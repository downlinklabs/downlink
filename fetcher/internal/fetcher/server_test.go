package fetcher

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-logr/logr/funcr"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

type fakeHistories map[string][]downlinkv1alpha1.SourceRevision

func (f fakeHistories) History(_ context.Context, namespace, name string) ([]downlinkv1alpha1.SourceRevision, error) {
	return f[namespace+"/"+name], nil
}

type serverFixture struct {
	server *Server
	signer *Signer
	digest string
	logs   *strings.Builder
}

func newServerFixture(t *testing.T) *serverFixture {
	t.Helper()
	store := &Store{Dir: t.TempDir()}
	digest, err := store.Put([]byte("archive"))
	if err != nil {
		t.Fatal(err)
	}
	signer := &Signer{Key: []byte("0123456789abcdef0123456789abcdef"), BaseURL: "http://fetcher"}
	logs := &strings.Builder{}
	var mu sync.Mutex
	logger := funcr.New(func(prefix, args string) {
		mu.Lock()
		defer mu.Unlock()
		logs.WriteString(prefix + args + "\n")
	}, funcr.Options{Verbosity: 1})
	histories := fakeHistories{
		"team-a/probe": {{Revision: testRevision, Digest: digest}, {Revision: "rev0", Digest: "sha256:" + strings.Repeat("0", 64)}},
	}
	server := &Server{Store: store, Signer: signer, Histories: histories, Log: logger, Ready: func() bool { return true }}
	return &serverFixture{server: server, signer: signer, digest: digest, logs: logs}
}

func (f *serverFixture) do(method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	f.server.Handler().ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func (f *serverFixture) path(ns, name, rev, token string) string {
	return fmt.Sprintf("/v1/artifacts/%s/%s/%s.tar.gz?token=%s", ns, name, rev, token)
}

func TestServerServesASignedHeldRevision(t *testing.T) {
	f := newServerFixture(t)
	rec := f.do(http.MethodGet, f.path(testNamespace, testName, testRevision, f.signer.Token(testNamespace, testName, testRevision)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/gzip" {
		t.Errorf("Content-Type = %q", ct)
	}
	if rec.Header().Get("Digest") == "" {
		t.Error("missing Digest header")
	}
	if body, _ := io.ReadAll(rec.Body); string(body) != "archive" {
		t.Errorf("body = %q", body)
	}
}

func TestServerHeadHasNoBody(t *testing.T) {
	f := newServerFixture(t)
	rec := f.do(http.MethodHead, f.path(testNamespace, testName, testRevision, f.signer.Token(testNamespace, testName, testRevision)))
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD = %d with %d body bytes, want 200 and none", rec.Code, rec.Body.Len())
	}
}

func TestServerRefusesBadTokensBeforeCheckingExistence(t *testing.T) {
	f := newServerFixture(t)
	for name, path := range map[string]string{
		"missing token":          "/v1/artifacts/team-a/probe/rev1.tar.gz",
		"wrong token":            f.path(testNamespace, testName, testRevision, "AAAA"),
		"unknown test bad token": f.path("team-z", "nope", testRevision, "AAAA"),
	} {
		rec := f.do(http.MethodGet, path)
		if rec.Code != http.StatusForbidden || rec.Body.Len() != 0 {
			t.Errorf("%s: %d with %d body bytes, want 403 and empty", name, rec.Code, rec.Body.Len())
		}
	}
}

func TestServerNotFound(t *testing.T) {
	f := newServerFixture(t)
	for name, rev := range map[string]string{"revision not in history": "rev9", "blob missing": "rev0"} {
		rec := f.do(http.MethodGet, f.path(testNamespace, testName, rev, f.signer.Token(testNamespace, testName, rev)))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", name, rec.Code)
		}
	}
}

func TestServerNeverLogsTokens(t *testing.T) {
	f := newServerFixture(t)
	token := f.signer.Token(testNamespace, testName, testRevision)
	f.do(http.MethodGet, f.path(testNamespace, testName, testRevision, token))
	f.do(http.MethodGet, f.path(testNamespace, testName, testRevision, "AAAA"))
	if strings.Contains(f.logs.String(), "token") || strings.Contains(f.logs.String(), token) {
		t.Errorf("logs contain the token:\n%s", f.logs.String())
	}
	if !strings.Contains(f.logs.String(), "/v1/artifacts/team-a/probe/rev1.tar.gz") {
		t.Errorf("logs do not record the request path:\n%s", f.logs.String())
	}
}

func TestServerHealth(t *testing.T) {
	f := newServerFixture(t)
	if rec := f.do(http.MethodGet, "/healthz"); rec.Code != http.StatusOK {
		t.Errorf("/healthz = %d", rec.Code)
	}
	if rec := f.do(http.MethodGet, "/readyz"); rec.Code != http.StatusOK {
		t.Errorf("/readyz = %d when ready", rec.Code)
	}
	f.server.Ready = func() bool { return false }
	if rec := f.do(http.MethodGet, "/readyz"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("/readyz = %d when not ready, want 503", rec.Code)
	}
}

func TestServerRefusalsAreIndistinguishable(t *testing.T) {
	f := newServerFixture(t)
	tokenA := f.signer.Token(testNamespace, testName, testRevision)
	paths := map[string]string{
		"token for another namespace": f.path("team-b", testName, testRevision, tokenA),
		"token for another revision":  f.path(testNamespace, testName, "rev0", tokenA),
		"truncated token":             f.path(testNamespace, testName, testRevision, tokenA[:len(tokenA)-4]),
		"padded token":                f.path(testNamespace, testName, testRevision, tokenA+"=="),
		"missing token":               "/v1/artifacts/team-a/probe/rev1.tar.gz",
	}
	var reference *httptest.ResponseRecorder
	for name, path := range paths {
		rec := f.do(http.MethodGet, path)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, rec.Code)
		}
		if reference == nil {
			reference = rec
			continue
		}
		if rec.Body.String() != reference.Body.String() || len(rec.Header()) != len(reference.Header()) {
			t.Errorf("%s: response differs from other refusals", name)
		}
	}
}
