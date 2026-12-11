package controller

import (
	"context"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	sigsyaml "sigs.k8s.io/yaml"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

const inlineGoldenPath = "testdata/golden/inline_cronworkflow.yaml"

var _ = Describe("SyntheticTest inline compatibility", func() {
	ctx := context.Background()

	It("stores an inline source unchanged", func() {
		st := newSyntheticTest("compat-inline", downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline})
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(k8sClient.Delete, ctx, st)

		stored := &downlinkv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), stored)).To(Succeed())
		Expect(stored.Spec.Source.Inline).To(Equal(sampleInline))
		Expect(stored.Spec.Source.Git).To(BeNil())
		Expect(stored.Spec.Source.Bucket).To(BeNil())
		Expect(stored.Spec.Source.OCI).To(BeNil())
	})

	It("rejects an empty inline source", func() {
		u := &unstructured.Unstructured{Object: map[string]interface{}{
			"apiVersion": "downlinklabs.io/v1alpha1",
			"kind":       "SyntheticTest",
			"metadata":   map[string]interface{}{"name": "compat-empty-inline", "namespace": "default"},
			"spec": map[string]interface{}{
				"schedule": "*/5 * * * *",
				"source":   map[string]interface{}{"inline": ""},
			},
		}}
		err := k8sClient.Create(ctx, u)
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected Invalid, got %v", err)
		Expect(err.Error()).To(ContainSubstring("spec.source.inline"))
	})

	It("rejects a SyntheticTest with no source", func() {
		u := &unstructured.Unstructured{Object: map[string]interface{}{
			"apiVersion": "downlinklabs.io/v1alpha1",
			"kind":       "SyntheticTest",
			"metadata":   map[string]interface{}{"name": "compat-no-source", "namespace": "default"},
			"spec":       map[string]interface{}{"schedule": "*/5 * * * *"},
		}}
		err := k8sClient.Create(ctx, u)
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected Invalid, got %v", err)
		Expect(err.Error()).To(ContainSubstring("spec.source"))
	})

	It("builds the same CronWorkflow spec for an inline source as before the source union", func() {
		builder := &DefaultWorkflowBuilder{RunnerImage: "test-runner:v1", PushgatewayURL: "http://pushgateway:9091"}
		st := newSyntheticTest("golden-inline", downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline})

		cw, err := builder.BuildCronWorkflow(ctx, st)
		Expect(err).NotTo(HaveOccurred())
		actual, err := sigsyaml.Marshal(cw.Spec)
		Expect(err).NotTo(HaveOccurred())

		if os.Getenv("UPDATE_GOLDEN") != "" {
			Expect(os.MkdirAll(filepath.Dir(inlineGoldenPath), 0o755)).To(Succeed())
			Expect(os.WriteFile(inlineGoldenPath, actual, 0o644)).To(Succeed())
		}

		expected, err := os.ReadFile(inlineGoldenPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(actual)).To(Equal(string(expected)))
	})
})
