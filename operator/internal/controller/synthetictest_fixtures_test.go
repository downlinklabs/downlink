package controller

import (
	gridv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const sampleInline = "import { test } from '@playwright/test'; test('noop', () => {});"

func newSyntheticTest(name string, source gridv1alpha1.SyntheticTestSource) *gridv1alpha1.SyntheticTest {
	return &gridv1alpha1.SyntheticTest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
		},
		Spec: gridv1alpha1.SyntheticTestSpec{
			Schedule:   "*/5 * * * *",
			Entrypoint: "run",
			Source:     source,
		},
	}
}
