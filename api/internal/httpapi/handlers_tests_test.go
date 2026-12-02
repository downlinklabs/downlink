package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/downlinklabs/downlink/api/internal/httpapi"
)

// fakeStore is a test double for httpapi.Store.
type fakeStore struct {
	tests []httpapi.SyntheticTestView
	runs  []httpapi.SyntheticTestRunView
	err   error
}

func (f *fakeStore) ListTests(_ context.Context, _ string) ([]httpapi.SyntheticTestView, error) {
	return f.tests, f.err
}

func (f *fakeStore) GetTest(_ context.Context, _, _, name string) (*httpapi.SyntheticTestView, error) {
	if f.err != nil {
		return nil, f.err
	}
	for i := range f.tests {
		if f.tests[i].Name == name {
			return &f.tests[i], nil
		}
	}
	return nil, httpapi.ErrNotFound
}

func (f *fakeStore) ListRuns(_ context.Context, _, _, _ string, _ int) ([]httpapi.SyntheticTestRunView, error) {
	return f.runs, f.err
}

func (f *fakeStore) GetRun(_ context.Context, _, _, name string) (*httpapi.SyntheticTestRunView, error) {
	if f.err != nil {
		return nil, f.err
	}
	for i := range f.runs {
		if f.runs[i].Name == name {
			return &f.runs[i], nil
		}
	}
	return nil, httpapi.ErrNotFound
}

func buildRouter(store httpapi.Store, apiKey, clusterID string) http.Handler {
	server := httpapi.NewServer(":0", apiKey, clusterID, store, nil, nil, nil)
	return server.RouterForTest()
}

func TestListTests_ReturnsAllTests(t *testing.T) {
	phase := "Succeeded"
	ts := time.Now()
	store := &fakeStore{tests: []httpapi.SyntheticTestView{
		{Cluster: "test-cluster", Namespace: "default", Name: "my-test", Schedule: "*/5 * * * *",
			LastRunPhase: &phase, LastRunAt: &ts},
	}}

	r := buildRouter(store, "secret", "test-cluster")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests", nil)
	req.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 got %d: %s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	tests, ok := body["tests"].([]any)
	if !ok || len(tests) != 1 {
		t.Fatalf("expected 1 test, got %v", body)
	}
	item := tests[0].(map[string]any)
	if item["cluster"] != "test-cluster" {
		t.Errorf("expected cluster=test-cluster, got %v", item["cluster"])
	}
}

func TestGetTest_Returns200(t *testing.T) {
	store := &fakeStore{tests: []httpapi.SyntheticTestView{
		{Cluster: "c", Namespace: "ns", Name: "my-test"},
	}}

	r := buildRouter(store, "key", "c")

	chiR := chi.NewRouter()
	chiR.Mount("/", r)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests/ns/my-test", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 got %d", w.Code)
	}
}

func TestGetTest_Returns404WhenNotFound(t *testing.T) {
	store := &fakeStore{tests: []httpapi.SyntheticTestView{}}

	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests/ns/missing", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 got %d", w.Code)
	}
	var body httpapi.ErrorResponse
	_ = json.NewDecoder(w.Body).Decode(&body)
	if body.Code != "not_found" {
		t.Errorf("expected code=not_found, got %q", body.Code)
	}
}

func TestListTests_Returns401WithoutKey(t *testing.T) {
	store := &fakeStore{}
	r := buildRouter(store, "secret", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 got %d", w.Code)
	}
}

func TestClusterID_PropagatesInListResponse(t *testing.T) {
	store := &fakeStore{tests: []httpapi.SyntheticTestView{
		{Cluster: "my-cluster", Namespace: "ns", Name: "t"},
	}}
	r := buildRouter(store, "k", "my-cluster")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests", nil)
	req.Header.Set("Authorization", "Bearer k")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if !strings.Contains(w.Body.String(), "my-cluster") {
		t.Errorf("cluster field not in response: %s", w.Body.String())
	}
}
