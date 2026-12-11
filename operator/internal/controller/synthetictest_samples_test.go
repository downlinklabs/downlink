package controller

import (
	"context"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	sigsyaml "sigs.k8s.io/yaml"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

var _ = Describe("SyntheticTest samples", func() {
	ctx := context.Background()

	DescribeTable("are valid against the CRD",
		func(file, name string) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "config", "samples", file))
			Expect(err).NotTo(HaveOccurred())

			st := &downlinkv1alpha1.SyntheticTest{}
			Expect(sigsyaml.UnmarshalStrict(raw, st)).To(Succeed())
			st.Namespace = testNamespace
			st.Name = name

			Expect(k8sClient.Create(ctx, st)).To(Succeed())
			DeferCleanup(k8sClient.Delete, ctx, st)
		},
		Entry("inline", "cache_v1alpha1_synthetictest.yaml", "sample-inline"),
		Entry("git", "synthetictest_git.yaml", "sample-git"),
		Entry("bucket", "synthetictest_bucket.yaml", "sample-bucket"),
		Entry("oci", "synthetictest_oci.yaml", "sample-oci"),
	)
})
