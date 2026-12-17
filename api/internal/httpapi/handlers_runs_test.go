package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/downlinklabs/downlink/api/internal/httpapi"
)

func TestListRuns_Returns404WhenParentTestMissing(t *testing.T) {
	store := &fakeStore{tests: []httpapi.SyntheticTestView{}} // no tests
	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests/ns/missing/runs", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 got %d: %s", w.Code, w.Body.String())
	}
	var body httpapi.ErrorResponse
	_ = json.NewDecoder(w.Body).Decode(&body)
	if body.Code != "not_found" {
		t.Errorf("expected code=not_found, got %q", body.Code)
	}
}

func TestListRuns_ReturnsRunsForKnownTest(t *testing.T) {
	store := &fakeStore{
		tests: []httpapi.SyntheticTestView{{Name: "my-test", Namespace: "ns"}},
		runs:  []httpapi.SyntheticTestRunView{{Name: "run-1", TestName: "my-test", Phase: "Succeeded"}},
	}
	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests/ns/my-test/runs", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 got %d: %s", w.Code, w.Body.String())
	}
	var body map[string]any
	_ = json.NewDecoder(w.Body).Decode(&body)
	runs, ok := body["runs"].([]any)
	if !ok || len(runs) != 1 {
		t.Fatalf("expected 1 run, got %v", body)
	}
}

func TestGetRun_Returns200(t *testing.T) {
	store := &fakeStore{
		runs: []httpapi.SyntheticTestRunView{{Name: "run-abc", Namespace: "ns", Phase: "Succeeded"}},
	}
	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/ns/run-abc", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 got %d: %s", w.Code, w.Body.String())
	}
}

func TestGetRun_Returns404WhenMissing(t *testing.T) {
	store := &fakeStore{runs: []httpapi.SyntheticTestRunView{}}
	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/ns/missing-run", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 got %d", w.Code)
	}
}

func TestListRuns_NullArtifactAndMessageSerializedCorrectly(t *testing.T) {
	store := &fakeStore{
		tests: []httpapi.SyntheticTestView{{Name: "t", Namespace: "ns"}},
		runs: []httpapi.SyntheticTestRunView{
			{Name: "r", TestName: "t", Phase: "Succeeded", ArtifactURL: nil, Message: nil},
		},
	}
	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests/ns/t/runs", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 got %d", w.Code)
	}
	body := w.Body.String()
	if !contains(body, `"artifactUrl":null`) {
		t.Errorf("expected artifactUrl:null in %s", body)
	}
	if !contains(body, `"message":null`) {
		t.Errorf("expected message:null in %s", body)
	}
}

func TestListRuns_SourceFieldsSerialized(t *testing.T) {
	sourceType, revision := "inline", "sha256:abc"
	store := &fakeStore{
		tests: []httpapi.SyntheticTestView{{Name: "t", Namespace: "ns"}},
		runs: []httpapi.SyntheticTestRunView{
			{Name: "r", TestName: "t", Phase: "Succeeded", SourceType: &sourceType, SourceRevision: &revision},
		},
	}
	body := listRunsBody(t, store)
	if !contains(body, `"sourceType":"inline"`) {
		t.Errorf("expected sourceType:inline in %s", body)
	}
	if !contains(body, `"sourceRevision":"sha256:abc"`) {
		t.Errorf("expected sourceRevision in %s", body)
	}
}

func TestListRuns_NullSourceFieldsSerialized(t *testing.T) {
	store := &fakeStore{
		tests: []httpapi.SyntheticTestView{{Name: "t", Namespace: "ns"}},
		runs:  []httpapi.SyntheticTestRunView{{Name: "r", TestName: "t", Phase: "Succeeded"}},
	}
	body := listRunsBody(t, store)
	if !contains(body, `"sourceType":null`) {
		t.Errorf("expected sourceType:null in %s", body)
	}
	if !contains(body, `"sourceRevision":null`) {
		t.Errorf("expected sourceRevision:null in %s", body)
	}
}

func listRunsBody(t *testing.T, store *fakeStore) string {
	t.Helper()
	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests/ns/t/runs", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 got %d", w.Code)
	}
	return w.Body.String()
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && containsStr(s, sub))
}

func containsStr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestListRuns_FetchFailureFieldsSerialized(t *testing.T) {
	reason, message := "NotFound", "m"
	store := &fakeStore{
		tests: []httpapi.SyntheticTestView{{Name: "t", Namespace: "ns"}},
		runs: []httpapi.SyntheticTestRunView{
			{Name: "r1", TestName: "t", Phase: "SourceFetchFailed", FetchFailureReason: &reason, FetchFailureMessage: &message},
			{Name: "r2", TestName: "t", Phase: "Succeeded"},
		},
	}
	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tests/ns/t/runs", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 got %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{`"fetchFailureReason":"NotFound"`, `"fetchFailureMessage":"m"`, `"fetchFailureReason":null`, `"fetchFailureMessage":null`} {
		if !contains(body, want) {
			t.Errorf("expected %s in %s", want, body)
		}
	}
}

func TestGetRun_FetchFailureFieldsSerialized(t *testing.T) {
	reason, message := "Unauthorized", "token rejected"
	store := &fakeStore{
		runs: []httpapi.SyntheticTestRunView{{Name: "run-abc", Namespace: "ns", Phase: "SourceFetchFailed",
			FetchFailureReason: &reason, FetchFailureMessage: &message}},
	}
	r := buildRouter(store, "key", "c")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/ns/run-abc", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 got %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{`"phase":"SourceFetchFailed"`, `"fetchFailureReason":"Unauthorized"`, `"fetchFailureMessage":"token rejected"`} {
		if !contains(body, want) {
			t.Errorf("expected %s in %s", want, body)
		}
	}
}
