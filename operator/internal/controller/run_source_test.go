package controller

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

const (
	declaredRevision = "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	reportedRevision = "3f2a9c1e0b7d4a6f8e2c5b1d9a0f7e3c6b4d2a18"
)

type node struct {
	id       string
	nodeType wfv1.NodeType
	reported *string
}

func podNode(id string) node { return node{id: id, nodeType: wfv1.NodeTypePod} }

func reportingPodNode(id, revision string) node {
	return node{id: id, nodeType: wfv1.NodeTypePod, reported: &revision}
}

func workflowWithSource(annotations map[string]string, nodes ...node) *wfv1.Workflow {
	wf := &wfv1.Workflow{
		ObjectMeta: metav1.ObjectMeta{Name: "wf", Annotations: annotations},
		Status:     wfv1.WorkflowStatus{Nodes: wfv1.Nodes{}},
	}
	for _, n := range nodes {
		status := wfv1.NodeStatus{ID: n.id, Type: n.nodeType}
		if n.reported != nil {
			status.Outputs = &wfv1.Outputs{Parameters: []wfv1.Parameter{
				{Name: builderpkg.SourceRevisionParameter, Value: wfv1.AnyStringPtr(*n.reported)},
			}}
		}
		wf.Status.Nodes[n.id] = status
	}
	return wf
}

func declared(sourceType, revision string) map[string]string {
	annotations := map[string]string{builderpkg.SourceTypeAnnotation: sourceType}
	if revision != "" {
		annotations[builderpkg.SourceRevisionAnnotation] = revision
	}
	return annotations
}

var _ = Describe("resolveRunSource", func() {
	DescribeTable("resolves the source of a completed workflow",
		func(wf *wfv1.Workflow, expected *downlinkv1alpha1.RunSource) {
			Expect(resolveRunSource(wf)).To(Equal(expected))
		},
		Entry("no source annotation: workflow predates source tracking",
			workflowWithSource(nil, podNode("a")),
			nil),
		Entry("inline with a pod node records the declared revision",
			workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeInline), declaredRevision), podNode("a")),
			&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeInline, Revision: declaredRevision}),
		Entry("inline without a pod node leaves the revision empty",
			workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeInline), declaredRevision), node{id: "a", nodeType: wfv1.NodeTypeSteps}),
			&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeInline}),
		Entry("inline with no nodes leaves the revision empty",
			workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeInline), declaredRevision)),
			&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeInline}),
		Entry("git with a reported revision records it",
			workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeGit), ""), reportingPodNode("a", reportedRevision)),
			&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeGit, Revision: reportedRevision}),
		Entry("a reported revision takes precedence over the declared one",
			workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeOCI), declaredRevision), reportingPodNode("a", reportedRevision)),
			&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeOCI, Revision: reportedRevision}),
		Entry("an empty reported revision falls back to the declared one",
			workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeInline), declaredRevision), reportingPodNode("a", "")),
			&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeInline, Revision: declaredRevision}),
		Entry("git with no reported revision leaves the revision empty",
			workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeGit), ""), podNode("a")),
			&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeGit}),
	)

	It("leaves a declared revision empty when the source fetch failed", func() {
		wf := workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeGit), reportedRevision), podNode("run-pod"))
		wf.Status.Nodes["b"] = wfv1.NodeStatus{ID: "b", Type: wfv1.NodeTypePod, TemplateName: builderpkg.SourceFetchTemplate, Phase: wfv1.NodeFailed}
		Expect(resolveRunSource(wf)).To(Equal(&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeGit}))
	})

	It("keeps a declared revision when no fetch failed", func() {
		wf := workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeGit), reportedRevision), podNode("run-pod"))
		wf.Status.Nodes["b"] = wfv1.NodeStatus{ID: "b", Type: wfv1.NodeTypePod, TemplateName: builderpkg.SourceFetchTemplate, Phase: wfv1.NodeSucceeded}
		Expect(resolveRunSource(wf)).To(Equal(&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeGit, Revision: reportedRevision}))
	})

	Context("a git run that downloads a fetcher-prepared revision", func() {
		fetcherWorkflow := func(phase wfv1.NodePhase, message string) *wfv1.Workflow {
			wf := workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeGit), reportedRevision))
			wf.Spec.Templates = []wfv1.Template{{
				Name: builderpkg.TestRunTemplate,
				Inputs: wfv1.Inputs{Artifacts: wfv1.Artifacts{{
					Name: builderpkg.TestsArtifactName, Path: "/app/tests",
					ArtifactLocation: wfv1.ArtifactLocation{HTTP: &wfv1.HTTPArtifact{URL: "http://fetcher/v1/artifacts/a/b/c.tar.gz?token=t"}},
				}}},
			}}
			wf.Status.Nodes["run-pod"] = wfv1.NodeStatus{ID: "run-pod", Type: wfv1.NodeTypePod,
				TemplateName: builderpkg.TestRunTemplate, Phase: phase, Message: message}
			return wf
		}

		It("records the declared commit when the tests passed", func() {
			Expect(resolveRunSource(fetcherWorkflow(wfv1.NodeSucceeded, ""))).To(Equal(
				&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeGit, Revision: reportedRevision}))
		})

		It("records the declared commit when the tests failed", func() {
			Expect(resolveRunSource(fetcherWorkflow(wfv1.NodeFailed, "main: Error (exit code 1)"))).To(Equal(
				&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeGit, Revision: reportedRevision}))
		})

		It("leaves the revision empty when the download failed", func() {
			wf := fetcherWorkflow(wfv1.NodeError, "init: Error (exit code 64): artifact tests failed to load: 404 Not Found")
			Expect(resolveRunSource(wf)).To(Equal(&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeGit}))
		})
	})

	It("picks the reported revision of the lowest node ID when several nodes report one", func() {
		wf := workflowWithSource(declared(string(downlinkv1alpha1.SourceTypeBucket), ""),
			reportingPodNode("wf-c", "rev-c"),
			reportingPodNode("wf-a", "rev-a"),
			reportingPodNode("wf-b", "rev-b"),
		)
		for range 20 {
			Expect(resolveRunSource(wf).Revision).To(Equal("rev-a"))
		}
	})
})
