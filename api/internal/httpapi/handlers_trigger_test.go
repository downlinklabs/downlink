package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	corev1 "k8s.io/api/core/v1"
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
	ociTest := &downlinkv1alpha1.SyntheticTest{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "checkout"},
		Spec: downlinkv1alpha1.SyntheticTestSpec{
			Source: downlinkv1alpha1.SyntheticTestSource{OCI: &downlinkv1alpha1.OCISource{Ref: "ghcr.io/acme/tests:v1"}},
		},
	}
	k8s := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ociTest).Build()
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

const (
	gitRevision = "3f2a9c1d5e8b7a6f4c3d2e1f0a9b8c7d6e5f4a3b"
	gitURL      = "http://downlink-fetcher.downlink.svc:8080/v1/artifacts/ns/checkout/" + gitRevision + ".tar.gz?token=t"
)

func gitSyntheticTest(source *downlinkv1alpha1.SourceStatus, conditions ...metav1.Condition) *downlinkv1alpha1.SyntheticTest {
	test := &downlinkv1alpha1.SyntheticTest{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "checkout"},
		Spec: downlinkv1alpha1.SyntheticTestSpec{
			Source:    downlinkv1alpha1.SyntheticTestSource{Git: &downlinkv1alpha1.GitSource{URL: "https://example.com/r.git", Ref: "main"}},
			Container: corev1.Container{Image: "runner:v1"},
		},
	}
	test.Status.Conditions = append([]metav1.Condition{{
		Type: downlinkv1alpha1.ConditionSourceSupported, Status: metav1.ConditionTrue, Reason: downlinkv1alpha1.ReasonSupported,
	}}, conditions...)
	if source != nil {
		source.SourceHash = downlinkv1alpha1.ExternalSourceHash(test.Spec.Source)
		test.Status.Source = source
	}
	return test
}

func triggerGit(t *testing.T, test *downlinkv1alpha1.SyntheticTest) (*httptest.ResponseRecorder, []wfv1.Workflow) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := downlinkv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := wfv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	k8s := fake.NewClientBuilder().WithScheme(scheme).WithObjects(test).WithStatusSubresource(test).Build()
	store := &fakeStore{tests: []httpapi.SyntheticTestView{{Cluster: "c", Namespace: "ns", Name: "checkout"}}}
	server := httpapi.NewServer(":0", "key", "c", store, k8s, scheme, &builder.DefaultWorkflowBuilder{})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tests/ns/checkout/trigger", nil)
	req.Header.Set("Authorization", "Bearer key")
	w := httptest.NewRecorder()
	server.RouterForTest().ServeHTTP(w, req)

	var workflows wfv1.WorkflowList
	if err := k8s.List(req.Context(), &workflows); err != nil {
		t.Fatal(err)
	}
	return w, workflows.Items
}

func TestTrigger_Returns409WhenTheSourceIsNotReady(t *testing.T) {
	pending := metav1.Condition{Type: downlinkv1alpha1.ConditionSourceReady, Status: metav1.ConditionUnknown,
		Reason: downlinkv1alpha1.ReasonPending, Message: "waiting for the fetcher to prepare this source"}
	w, workflows := triggerGit(t, gitSyntheticTest(nil, pending))

	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409 got %d: %s", w.Code, w.Body.String())
	}
	var body httpapi.ErrorResponse
	_ = json.NewDecoder(w.Body).Decode(&body)
	if body.Code != "source_not_ready" || body.Error != "source not ready: waiting for the fetcher to prepare this source" {
		t.Errorf("unexpected body %+v", body)
	}
	if len(workflows) != 0 {
		t.Errorf("expected no Workflow, got %d", len(workflows))
	}
}

func TestTrigger_Returns409WhenOnlyAStaleRevisionExists(t *testing.T) {
	test := gitSyntheticTest(&downlinkv1alpha1.SourceStatus{Revision: gitRevision, URL: gitURL})
	test.Status.Source.SourceHash = "sha256:stale"
	w, workflows := triggerGit(t, test)

	if w.Code != http.StatusConflict || len(workflows) != 0 {
		t.Fatalf("expected 409 and no Workflow, got %d and %d: %s", w.Code, len(workflows), w.Body.String())
	}
}

func TestTrigger_BuildsAGitRunPinnedToThePreparedRevision(t *testing.T) {
	w, workflows := triggerGit(t, gitSyntheticTest(&downlinkv1alpha1.SourceStatus{Revision: gitRevision, URL: gitURL}))

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 got %d: %s", w.Code, w.Body.String())
	}
	if len(workflows) != 1 {
		t.Fatalf("expected one Workflow, got %d", len(workflows))
	}
	wf := workflows[0]
	if got := wf.Annotations[builder.SourceRevisionAnnotation]; got != gitRevision {
		t.Errorf("source-revision = %q, want %q", got, gitRevision)
	}
	artifacts := wf.Spec.Templates[0].Inputs.Artifacts
	if len(artifacts) != 1 || artifacts[0].HTTP == nil || artifacts[0].HTTP.URL != gitURL {
		t.Errorf("unexpected input artifacts %+v", artifacts)
	}
}
