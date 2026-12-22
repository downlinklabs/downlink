package fetcher

import (
	"context"
	"encoding/json"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

func recordingClient(t *testing.T, patches *[]client.Patch) client.Client {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := downlinkv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	test := &downlinkv1alpha1.SyntheticTest{}
	test.Name, test.Namespace = testName, testNamespace
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(test).
		WithStatusSubresource(&downlinkv1alpha1.SyntheticTest{}).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, p client.Patch,
				opts ...client.SubResourcePatchOption) error {
				*patches = append(*patches, p)
				return c.SubResource(sub).Patch(ctx, obj, p, opts...)
			},
		}).Build()
}

func patchBody(t *testing.T, p client.Patch) map[string]any {
	t.Helper()
	if p.Type() != types.MergePatchType {
		t.Fatalf("patch type = %s, want merge patch", p.Type())
	}
	data, err := p.Data(nil)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestPatchSourceSendsOnlyStatusSource(t *testing.T) {
	var patches []client.Patch
	c := recordingClient(t, &patches)
	test := &downlinkv1alpha1.SyntheticTest{}
	test.Name, test.Namespace = testName, testNamespace

	if err := PatchSource(context.Background(), c, test, &downlinkv1alpha1.SourceStatus{Revision: "abc"}); err != nil {
		t.Fatal(err)
	}
	body := patchBody(t, patches[0])
	if len(body) != 1 {
		t.Fatalf("patch keys = %v, want only status", body)
	}
	status, _ := body["status"].(map[string]any)
	if len(status) != 1 || status["source"] == nil {
		t.Fatalf("status keys = %v, want only source", status)
	}
}

func TestPatchSourceNilRemovesIt(t *testing.T) {
	var patches []client.Patch
	c := recordingClient(t, &patches)
	test := &downlinkv1alpha1.SyntheticTest{}
	test.Name, test.Namespace = testName, testNamespace

	if err := PatchSource(context.Background(), c, test, nil); err != nil {
		t.Fatal(err)
	}
	status := patchBody(t, patches[0])["status"].(map[string]any)
	if v, ok := status["source"]; !ok || v != nil {
		t.Errorf("status.source = %v (present %v), want explicit null", v, ok)
	}
}

func TestPatchSourceClearsLastErrorExplicitly(t *testing.T) {
	var patches []client.Patch
	c := recordingClient(t, &patches)
	test := &downlinkv1alpha1.SyntheticTest{}
	test.Name, test.Namespace = testName, testNamespace

	if err := PatchSource(context.Background(), c, test, &downlinkv1alpha1.SourceStatus{Revision: "abc"}); err != nil {
		t.Fatal(err)
	}
	source := patchBody(t, patches[0])["status"].(map[string]any)["source"].(map[string]any)
	if v, ok := source["lastError"]; !ok || v != nil {
		t.Errorf("source.lastError = %v (present %v), want explicit null so a merge patch clears it", v, ok)
	}
}
