package controller

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

const (
	sampleInline       = "import { test } from '@playwright/test'; test('noop', () => {});"
	testNamespace      = "default"
	testSchedule       = "*/5 * * * *"
	testEntrypoint     = "run"
	testGitURL         = "https://example.com/r.git"
	testBucketURL      = "s3://acme/"
	testPushgatewayURL = "http://pushgateway:9091"
	testGitRef         = "main"
	testRunnerImage    = "test-runner:v1"
	testOCIRef         = "ghcr.io/acme/tests:v1"
)

func newSyntheticTest(name string, source downlinkv1alpha1.SyntheticTestSource) *downlinkv1alpha1.SyntheticTest {
	return &downlinkv1alpha1.SyntheticTest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testNamespace,
		},
		Spec: downlinkv1alpha1.SyntheticTestSpec{
			Schedule:   testSchedule,
			Entrypoint: testEntrypoint,
			Source:     source,
		},
	}
}

func newUnstructuredSyntheticTest(name string, source map[string]interface{}) *unstructured.Unstructured {
	spec := map[string]interface{}{"schedule": testSchedule}
	if source != nil {
		spec["source"] = source
	}
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": downlinkv1alpha1.GroupVersion.String(),
		"kind":       "SyntheticTest",
		"metadata":   map[string]interface{}{"name": name, "namespace": testNamespace},
		"spec":       spec,
	}}
}
