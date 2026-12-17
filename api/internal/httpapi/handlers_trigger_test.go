package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	"github.com/downlinklabs/downlink/api/internal/httpapi"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/pkg/builder"
)

func TestTrigger_Returns400ForUnsupportedSourceType(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := downlinkv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := wfv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	gitTest := &downlinkv1alpha1.SyntheticTest{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "checkout"},
		Spec: downlinkv1alpha1.SyntheticTestSpec{
			Source: downlinkv1alpha1.SyntheticTestSource{Git: &downlinkv1alpha1.GitSource{URL: "https://example.com/r.git"}},
		},
	}
	k8s := fake.NewClientBuilder().WithScheme(scheme).WithObjects(gitTest).Build()
	store := &fakeStore{tests: []httpapi.SyntheticTestView{{Cluster: "c", Namespace: "ns", Name: "checkout"}}}
	server := httpapi.NewServer(":0", "key", "c", store, k8s, scheme, &builder.DefaultWorkflowBuilder{})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tests/ns/checkout/trigger", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	server.RouterForTest().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 got %d: %s", w.Code, w.Body.String())
	}
	var body httpapi.ErrorResponse
	_ = json.NewDecoder(w.Body).Decode(&body)
	if body.Code != "unsupported_source" {
		t.Errorf("expected code=unsupported_source, got %q", body.Code)
	}

	var workflows wfv1.WorkflowList
	if err := k8s.List(req.Context(), &workflows); err != nil {
		t.Fatal(err)
	}
	if len(workflows.Items) != 0 {
		t.Errorf("expected no Workflow to be created, got %d", len(workflows.Items))
	}
}

func TestTrigger_SourceFetchFailedRunDoesNotBlock(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := downlinkv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := wfv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	inlineTest := &downlinkv1alpha1.SyntheticTest{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "checkout"},
		Spec: downlinkv1alpha1.SyntheticTestSpec{
			Source: downlinkv1alpha1.SyntheticTestSource{Inline: "test('x', async () => {})"},
		},
	}
	k8s := fake.NewClientBuilder().WithScheme(scheme).WithObjects(inlineTest).Build()
	store := &fakeStore{
		tests: []httpapi.SyntheticTestView{{Cluster: "c", Namespace: "ns", Name: "checkout"}},
		runs:  []httpapi.SyntheticTestRunView{{Namespace: "ns", Name: "checkout-1", TestName: "checkout", Phase: "SourceFetchFailed"}},
	}
	server := httpapi.NewServer(":0", "key", "c", store, k8s, scheme, &builder.DefaultWorkflowBuilder{})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tests/ns/checkout/trigger", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	server.RouterForTest().ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 got %d: %s", w.Code, w.Body.String())
	}
}
