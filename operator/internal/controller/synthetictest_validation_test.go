package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

const exactlyOneSourceMessage = "exactly one of inline, git, bucket, oci must be set"

var _ = Describe("SyntheticTest source validation", func() {
	ctx := context.Background()

	DescribeTable("rejects invalid source declarations at admission",
		func(name string, source downlinkv1alpha1.SyntheticTestSource, message string) {
			err := k8sClient.Create(ctx, newSyntheticTest(name, source))
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected Invalid, got %v", err)
			Expect(err.Error()).To(ContainSubstring(message))
		},
		Entry("no source type set", "invalid-empty",
			downlinkv1alpha1.SyntheticTestSource{}, exactlyOneSourceMessage),
		Entry("inline and git both set", "invalid-inline-git",
			downlinkv1alpha1.SyntheticTestSource{
				Inline: sampleInline,
				Git:    &downlinkv1alpha1.GitSource{URL: "https://example.com/r.git"},
			}, exactlyOneSourceMessage),
		Entry("git and oci both set", "invalid-git-oci",
			downlinkv1alpha1.SyntheticTestSource{
				Git: &downlinkv1alpha1.GitSource{URL: "https://example.com/r.git"},
				OCI: &downlinkv1alpha1.OCISource{Ref: "ghcr.io/acme/tests:v1"},
			}, exactlyOneSourceMessage),
		Entry("git without a url", "invalid-git-no-url",
			downlinkv1alpha1.SyntheticTestSource{Git: &downlinkv1alpha1.GitSource{}}, "spec.source.git.url"),
		Entry("bucket with an unknown provider", "invalid-bucket-provider",
			downlinkv1alpha1.SyntheticTestSource{Bucket: &downlinkv1alpha1.BucketSource{Provider: "minio", URL: "s3://b/"}},
			"spec.source.bucket.provider: Unsupported value"),
		Entry("oci without a ref", "invalid-oci-no-ref",
			downlinkv1alpha1.SyntheticTestSource{OCI: &downlinkv1alpha1.OCISource{}}, "spec.source.oci.ref"),
	)

	It("allows switching an existing test from inline to git", func() {
		st := newSyntheticTest("switch-inline-git", downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline})
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(k8sClient.Delete, ctx, st)

		st.Spec.Source = downlinkv1alpha1.SyntheticTestSource{Git: &downlinkv1alpha1.GitSource{URL: "https://example.com/r.git"}}
		Expect(k8sClient.Update(ctx, st)).To(Succeed())
	})

	It("rejects unknown source fields under strict field validation", func() {
		u := &unstructured.Unstructured{Object: map[string]interface{}{
			"apiVersion": "downlinklabs.io/v1alpha1",
			"kind":       "SyntheticTest",
			"metadata":   map[string]interface{}{"name": "invalid-unknown-field", "namespace": "default"},
			"spec": map[string]interface{}{
				"schedule": "*/5 * * * *",
				"source": map[string]interface{}{
					"git": map[string]interface{}{"url": "https://example.com/r.git", "refs": "main"},
				},
			},
		}}
		err := k8sClient.Create(ctx, u, client.FieldValidation("Strict"))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring(`unknown field "spec.source.git.refs"`))
	})
})
