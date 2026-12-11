package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

var _ = Describe("SyntheticTest source credentials", func() {
	ctx := context.Background()

	It("rejects a bucket source with both a ServiceAccount and a Secret", func() {
		err := k8sClient.Create(ctx, newSyntheticTest("creds-bucket-both", downlinkv1alpha1.SyntheticTestSource{
			Bucket: &downlinkv1alpha1.BucketSource{
				Provider:           "s3",
				URL:                "s3://acme/",
				ServiceAccountName: "reader",
				SecretRef:          &corev1.LocalObjectReference{Name: "s"},
			},
		}))
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected Invalid, got %v", err)
		Expect(err.Error()).To(ContainSubstring("set at most one of serviceAccountName, secretRef"))
	})

	It("accepts a bucket source with only a ServiceAccount", func() {
		st := newSyntheticTest("creds-bucket-sa", downlinkv1alpha1.SyntheticTestSource{
			Bucket: &downlinkv1alpha1.BucketSource{Provider: "s3", URL: "s3://acme/", ServiceAccountName: "reader"},
		})
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(k8sClient.Delete, ctx, st)
	})

	It("stores only the name of a git Secret reference", func() {
		st := newSyntheticTest("creds-git-secret", downlinkv1alpha1.SyntheticTestSource{
			Git: &downlinkv1alpha1.GitSource{
				URL:       "https://example.com/r.git",
				SecretRef: &corev1.LocalObjectReference{Name: "git-creds"},
			},
		})
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(k8sClient.Delete, ctx, st)

		stored := &downlinkv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), stored)).To(Succeed())
		Expect(stored.Spec.Source.Git.SecretRef).To(Equal(&corev1.LocalObjectReference{Name: "git-creds"}))
	})

	DescribeTable("rejects credential references with an empty name",
		func(name string, source downlinkv1alpha1.SyntheticTestSource, field string) {
			err := k8sClient.Create(ctx, newSyntheticTest(name, source))
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected Invalid, got %v", err)
			Expect(err.Error()).To(ContainSubstring(field))
			Expect(err.Error()).To(ContainSubstring("must name a Secret"))
		},
		Entry("git secretRef", "creds-empty-git",
			downlinkv1alpha1.SyntheticTestSource{Git: &downlinkv1alpha1.GitSource{
				URL: "https://example.com/r.git", SecretRef: &corev1.LocalObjectReference{},
			}}, "spec.source.git.secretRef"),
		Entry("bucket secretRef", "creds-empty-bucket",
			downlinkv1alpha1.SyntheticTestSource{Bucket: &downlinkv1alpha1.BucketSource{
				Provider: "s3", URL: "s3://acme/", SecretRef: &corev1.LocalObjectReference{},
			}}, "spec.source.bucket.secretRef"),
		Entry("oci pullSecrets", "creds-empty-oci",
			downlinkv1alpha1.SyntheticTestSource{OCI: &downlinkv1alpha1.OCISource{
				Ref: "ghcr.io/acme/tests:v1", PullSecrets: []corev1.LocalObjectReference{{Name: "ok"}, {}},
			}}, "spec.source.oci.pullSecrets"),
	)
})
