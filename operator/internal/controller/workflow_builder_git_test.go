package controller

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	sigsyaml "sigs.k8s.io/yaml"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

const (
	gitRevision           = "3f2a9c1d5e8b7a6f4c3d2e1f0a9b8c7d6e5f4a3b"
	gitNextRevision       = "8d0e4b2a5e8b7a6f4c3d2e1f0a9b8c7d6e5f4a3b"
	gitCronGoldenPath     = "testdata/golden/git_cronworkflow.yaml"
	gitWorkflowGoldenPath = "testdata/golden/git_workflow.yaml"
)

func fetcherURL(namespace, name, revision string) string {
	return "http://downlink-fetcher.downlink.svc:8080/v1/artifacts/" + namespace + "/" + name + "/" + revision +
		".tar.gz?token=Qm9"
}

func readyGitTest(name, revision string) *downlinkv1alpha1.SyntheticTest {
	st := newSyntheticTest(name, downlinkv1alpha1.SyntheticTestSource{
		Git: &downlinkv1alpha1.GitSource{URL: testGitURL, Ref: testGitRef, Path: "suite"},
	})
	st.Status.Source = &downlinkv1alpha1.SourceStatus{
		Revision:   revision,
		SourceHash: downlinkv1alpha1.ExternalSourceHash(st.Spec.Source),
		URL:        fetcherURL(st.Namespace, name, revision),
	}
	return st
}

func matchGolden(path string, value any) {
	actual, err := sigsyaml.Marshal(value)
	Expect(err).NotTo(HaveOccurred())
	if os.Getenv("UPDATE_GOLDEN") != "" {
		Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(Succeed())
		Expect(os.WriteFile(path, actual, 0o644)).To(Succeed())
	}
	expected, err := os.ReadFile(path)
	Expect(err).NotTo(HaveOccurred())
	Expect(string(actual)).To(Equal(string(expected)))
}

var _ = Describe("DefaultWorkflowBuilder for git sources", func() {
	ctx := context.Background()
	builder := &DefaultWorkflowBuilder{RunnerImage: testRunnerImage, PushgatewayURL: testPushgatewayURL}

	It("builds the golden CronWorkflow and Workflow", func() {
		cw, err := builder.BuildCronWorkflow(ctx, readyGitTest("golden-git", gitRevision))
		Expect(err).NotTo(HaveOccurred())
		matchGolden(gitCronGoldenPath, cw)

		wf, err := builder.BuildWorkflow(ctx, readyGitTest("golden-git", gitRevision))
		Expect(err).NotTo(HaveOccurred())
		matchGolden(gitWorkflowGoldenPath, wf)
	})

	It("W1: declares the revision that the artifact URL points at", func() {
		cw, err := builder.BuildCronWorkflow(ctx, readyGitTest("w1", gitRevision))
		Expect(err).NotTo(HaveOccurred())
		annotations := cw.Spec.WorkflowMetadata.Annotations
		Expect(annotations).To(HaveKeyWithValue(builderpkg.SourceTypeAnnotation, "git"))
		Expect(annotations).To(HaveKeyWithValue(builderpkg.SourceRevisionAnnotation, gitRevision))

		run := cw.Spec.WorkflowSpec.Templates[0]
		Expect(run.Inputs.Artifacts).To(HaveLen(1))
		artifact := run.Inputs.Artifacts[0]
		Expect(artifact.Name).To(Equal("tests"))
		Expect(artifact.Path).To(Equal("/app/tests"))
		Expect(artifact.HTTP).NotTo(BeNil())
		Expect(artifact.HTTP.URL).To(ContainSubstring("/" + gitRevision + ".tar.gz?"))
	})

	It("W2: mounts no ConfigMap, adds no init container and declares no source output", func() {
		cw, err := builder.BuildCronWorkflow(ctx, readyGitTest("w2", gitRevision))
		Expect(err).NotTo(HaveOccurred())
		spec := cw.Spec.WorkflowSpec
		Expect(spec.Volumes).To(BeEmpty())
		run := spec.Templates[0]
		Expect(run.InitContainers).To(BeEmpty())
		Expect(run.Container.VolumeMounts).To(BeEmpty())
		Expect(run.Outputs.Parameters).To(BeEmpty())
	})

	It("W3: builds identical output for the same SyntheticTest", func() {
		first, err := builder.BuildCronWorkflow(ctx, readyGitTest("w3", gitRevision))
		Expect(err).NotTo(HaveOccurred())
		second, err := builder.BuildCronWorkflow(ctx, readyGitTest("w3", gitRevision))
		Expect(err).NotTo(HaveOccurred())
		Expect(second).To(Equal(first))
	})

	It("W4: refuses to build until the fetcher has prepared the source", func() {
		st := readyGitTest("w4", gitRevision)
		st.Status.Source = nil
		_, err := builder.BuildCronWorkflow(ctx, st)
		Expect(err).To(MatchError(builderpkg.ErrSourceNotReady))
		_, err = builder.BuildWorkflow(ctx, st)
		Expect(err).To(MatchError(builderpkg.ErrSourceNotReady))

		st.Status.Source = &downlinkv1alpha1.SourceStatus{Revision: gitRevision}
		_, err = builder.BuildWorkflow(ctx, st)
		Expect(err).To(MatchError(builderpkg.ErrSourceNotReady))
	})

	It("W6: changes only the revision annotation and the artifact URL when the revision moves", func() {
		before, err := builder.BuildCronWorkflow(ctx, readyGitTest("w6", gitRevision))
		Expect(err).NotTo(HaveOccurred())
		after, err := builder.BuildCronWorkflow(ctx, readyGitTest("w6", gitNextRevision))
		Expect(err).NotTo(HaveOccurred())

		beforeYAML, err := sigsyaml.Marshal(before)
		Expect(err).NotTo(HaveOccurred())
		afterYAML, err := sigsyaml.Marshal(after)
		Expect(err).NotTo(HaveOccurred())
		normalised := strings.ReplaceAll(string(afterYAML), gitNextRevision, gitRevision)
		Expect(normalised).To(Equal(string(beforeYAML)))
	})
})
