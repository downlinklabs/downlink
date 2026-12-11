package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	gridv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

var _ = Describe("SyntheticTest source types", func() {
	ctx := context.Background()

	createAndReadBack := func(name string, source gridv1alpha1.SyntheticTestSource) gridv1alpha1.SyntheticTestSource {
		st := newSyntheticTest(name, source)
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(k8sClient.Delete, ctx, st)

		stored := &gridv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), stored)).To(Succeed())
		return stored.Spec.Source
	}

	It("accepts a fully specified git source", func() {
		git := &gridv1alpha1.GitSource{
			URL:       "https://github.com/acme/synthetics.git",
			Ref:       "release",
			Path:      "checkout/",
			SecretRef: &corev1.LocalObjectReference{Name: "synthetics-git"},
		}
		Expect(createAndReadBack("source-git-full", gridv1alpha1.SyntheticTestSource{Git: git}).Git).To(Equal(git))
	})

	It("defaults git ref to main and path to the repository root", func() {
		stored := createAndReadBack("source-git-defaults", gridv1alpha1.SyntheticTestSource{
			Git: &gridv1alpha1.GitSource{URL: "https://github.com/acme/synthetics.git"},
		})
		Expect(stored.Git.Ref).To(Equal("main"))
		Expect(stored.Git.Path).To(BeEmpty())
	})

	It("accepts an s3 bucket source using workload identity", func() {
		bucket := &gridv1alpha1.BucketSource{
			Provider:           "s3",
			URL:                "s3://acme-synthetics/checkout/",
			ServiceAccountName: "synthetics-reader",
		}
		Expect(createAndReadBack("source-bucket-s3", gridv1alpha1.SyntheticTestSource{Bucket: bucket}).Bucket).To(Equal(bucket))
	})

	It("accepts a gcs bucket source using a Secret reference", func() {
		bucket := &gridv1alpha1.BucketSource{
			Provider:  "gcs",
			URL:       "gs://acme-synthetics/checkout/",
			SecretRef: &corev1.LocalObjectReference{Name: "synthetics-gcs"},
		}
		Expect(createAndReadBack("source-bucket-gcs", gridv1alpha1.SyntheticTestSource{Bucket: bucket}).Bucket).To(Equal(bucket))
	})

	It("accepts an azure bucket source with only a URL", func() {
		bucket := &gridv1alpha1.BucketSource{
			Provider: "azure",
			URL:      "https://acme.blob.core.windows.net/synthetics/checkout/",
		}
		Expect(createAndReadBack("source-bucket-azure", gridv1alpha1.SyntheticTestSource{Bucket: bucket}).Bucket).To(Equal(bucket))
	})

	It("accepts an oci source with pull secrets", func() {
		oci := &gridv1alpha1.OCISource{
			Ref:         "ghcr.io/acme/checkout-tests:v1.4.2",
			PullSecrets: []corev1.LocalObjectReference{{Name: "ghcr-pull"}},
		}
		Expect(createAndReadBack("source-oci", gridv1alpha1.SyntheticTestSource{OCI: oci}).OCI).To(Equal(oci))
	})
})
