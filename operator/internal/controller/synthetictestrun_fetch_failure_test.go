package controller

import (
	"context"
	"strings"
	"time"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/internal/monitoring"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

func newTestFetchFailureCounter(reg *prometheus.Registry) *prometheus.CounterVec {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "synthetic_source_fetch_failures_total",
		Help: "Synthetic test runs that ended because their test source could not be fetched",
	}, monitoring.FetchFailureLabelNames)
	reg.MustRegister(c)
	return c
}

func makeFetchFailedWorkflow(name, testName, sourceType, reason string) *wfv1.Workflow {
	finishedAt := metav1.NewTime(time.Now())
	wf := makeCompletedWorkflow(name, testName, wfv1.WorkflowFailed, &finishedAt)
	wf.Annotations = map[string]string{builderpkg.SourceTypeAnnotation: sourceType}
	fetch := wfv1.NodeStatus{ID: name + "-fetch", Name: name + "-fetch", Type: wfv1.NodeTypePod,
		TemplateName: builderpkg.SourceFetchTemplate, Phase: wfv1.NodeFailed, Message: "exit code 1"}
	if reason != "" {
		fetch.Outputs = &wfv1.Outputs{Parameters: []wfv1.Parameter{
			{Name: builderpkg.SourceFetchReasonParameter, Value: wfv1.AnyStringPtr(reason)},
		}}
	}
	wf.Status.Nodes = wfv1.Nodes{fetch.ID: fetch}
	return wf
}

func withRunNode(wf *wfv1.Workflow, phase wfv1.NodePhase, message string) *wfv1.Workflow {
	id := wf.Name + "-run"
	if wf.Status.Nodes == nil {
		wf.Status.Nodes = wfv1.Nodes{}
	}
	wf.Status.Nodes[id] = wfv1.NodeStatus{ID: id, Name: id, Type: wfv1.NodeTypePod,
		TemplateName: builderpkg.TestRunTemplate, Phase: phase, Message: message}
	return wf
}

var _ = Describe("SyntheticTestRun fetch failures", func() {
	ctx := context.Background()
	const ns = testNamespace

	createTest := func(name string, labels map[string]string) {
		st := newSyntheticTest(name, downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline})
		st.Labels = labels
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, st))).To(Succeed()) })
	}

	createWorkflow := func(wf *wfv1.Workflow) {
		status := wf.Status
		Expect(k8sClient.Create(ctx, wf)).To(Succeed())
		wf.Status = status
		Expect(k8sClient.Update(ctx, wf)).To(Succeed())
		DeferCleanup(func() {
			Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, wf))).To(Succeed())
			run := &downlinkv1alpha1.SyntheticTestRun{ObjectMeta: metav1.ObjectMeta{Name: wf.Name, Namespace: ns}}
			Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, run))).To(Succeed())
		})
	}

	var (
		reg        *prometheus.Registry
		counter    *prometheus.CounterVec
		reconciler *SyntheticTestRunReconciler
	)

	BeforeEach(func() {
		var h *prometheus.HistogramVec
		reg, h = newTestRegistry()
		counter = newTestFetchFailureCounter(reg)
		reconciler = &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h, FetchFailureCounter: counter}
	})

	fetchFailures := func(labels prometheus.Labels) float64 {
		return testutil.ToFloat64(counter.With(labels))
	}

	totalFetchFailures := func() int {
		mfs, err := reg.Gather()
		Expect(err).NotTo(HaveOccurred())
		total := 0
		for _, mf := range mfs {
			if mf.GetName() == "synthetic_source_fetch_failures_total" {
				for _, m := range mf.GetMetric() {
					total += int(m.GetCounter().GetValue())
				}
			}
		}
		return total
	}

	reconcileRun := func(name string) *downlinkv1alpha1.SyntheticTestRun {
		_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: name, Namespace: ns}})
		Expect(err).NotTo(HaveOccurred())
		run := &downlinkv1alpha1.SyntheticTestRun{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: ns}, run)).To(Succeed())
		return run
	}

	probeSamples := func(testName string) uint64 {
		mfs, err := reg.Gather()
		Expect(err).NotTo(HaveOccurred())
		return sampleCountForLabels(mfs, map[string]string{monitoring.LabelTestName: testName})
	}

	It("records SourceFetchFailed with the reported reason and no revision", func() {
		createTest("ff-reported", nil)
		createWorkflow(makeFetchFailedWorkflow("ff-reported-run", "ff-reported", string(downlinkv1alpha1.SourceTypeOCI), "Unauthorized"))

		run := reconcileRun("ff-reported-run")
		Expect(run.Status.Phase).To(Equal(downlinkv1alpha1.PhaseSourceFetchFailed))
		Expect(run.Status.FetchFailure).NotTo(BeNil())
		Expect(run.Status.FetchFailure.Reason).To(Equal(downlinkv1alpha1.FetchFailureUnauthorized))
		Expect(run.Status.Source).To(Equal(&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeOCI}))
	})

	It("does not observe the probe histogram for a fetch failure", func() {
		createTest("ff-no-probe", nil)
		createWorkflow(makeFetchFailedWorkflow("ff-no-probe-run", "ff-no-probe", string(downlinkv1alpha1.SourceTypeOCI), ""))

		reconcileRun("ff-no-probe-run")
		Expect(probeSamples("ff-no-probe")).To(BeZero())
	})

	It("sets the SyntheticTest's last run phase to SourceFetchFailed", func() {
		createTest("ff-last-phase", nil)
		createWorkflow(makeFetchFailedWorkflow("ff-last-phase-run", "ff-last-phase", string(downlinkv1alpha1.SourceTypeOCI), "NotFound"))

		reconcileRun("ff-last-phase-run")
		st := &downlinkv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "ff-last-phase", Namespace: ns}, st)).To(Succeed())
		Expect(st.Status.LastRunPhase).To(Equal(downlinkv1alpha1.PhaseSourceFetchFailed))
	})

	It("keeps an ordinary test failure as Failed and observes the probe histogram", func() {
		createTest("ff-test-failure", nil)
		finishedAt := metav1.NewTime(time.Now())
		createWorkflow(withRunNode(makeCompletedWorkflow("ff-test-failure-run", "ff-test-failure", wfv1.WorkflowFailed, &finishedAt),
			wfv1.NodeFailed, "Error (exit code 1)"))

		run := reconcileRun("ff-test-failure-run")
		Expect(run.Status.Phase).To(Equal(string(wfv1.WorkflowFailed)))
		Expect(run.Status.FetchFailure).To(BeNil())
		mfs, err := reg.Gather()
		Expect(err).NotTo(HaveOccurred())
		Expect(sampleCountForLabels(mfs, map[string]string{monitoring.LabelTestName: "ff-test-failure", monitoring.LabelStatus: "failed"})).To(Equal(uint64(1)))
	})

	It("is stable across re-reconciles", func() {
		createTest("ff-idempotent", nil)
		createWorkflow(makeFetchFailedWorkflow("ff-idempotent-run", "ff-idempotent", string(downlinkv1alpha1.SourceTypeOCI), "Timeout"))

		first := reconcileRun("ff-idempotent-run")
		second := reconcileRun("ff-idempotent-run")
		Expect(second.Status.Phase).To(Equal(first.Status.Phase))
		Expect(second.Status.FetchFailure).To(Equal(first.Status.FetchFailure))
	})

	It("classifies an input-artifact failure on the test pod and sanitises its message", func() {
		createTest("ff-artifact", nil)
		finishedAt := metav1.NewTime(time.Now())
		wf := makeCompletedWorkflow("ff-artifact-run", "ff-artifact", wfv1.WorkflowFailed, &finishedAt)
		wf.Annotations = map[string]string{
			builderpkg.SourceTypeAnnotation:     string(downlinkv1alpha1.SourceTypeBucket),
			builderpkg.SourceRevisionAnnotation: "etag-123",
		}
		message := `init: Error (exit code 64): artifact tests failed to load: failed to get file: Get "https://team-tests.s3.amazonaws.com/checkout/tests.tgz?X-Amz-Signature=abc": The specified key does not exist. ` + strings.Repeat("x", 2000)
		wf.Spec.Entrypoint = builderpkg.TestRunTemplate
		wf.Spec.Templates = []wfv1.Template{{
			Name:      builderpkg.TestRunTemplate,
			Inputs:    wfv1.Inputs{Artifacts: wfv1.Artifacts{{Name: builderpkg.TestsArtifactName, Path: "/tests"}}},
			Container: &corev1.Container{Name: "main", Image: "runner"},
		}}
		createWorkflow(withRunNode(wf, wfv1.NodeFailed, message))

		run := reconcileRun("ff-artifact-run")
		Expect(run.Status.Phase).To(Equal(downlinkv1alpha1.PhaseSourceFetchFailed))
		Expect(run.Status.FetchFailure.Reason).To(Equal(downlinkv1alpha1.FetchFailureNotFound))
		Expect(run.Status.Message).To(Equal(run.Status.FetchFailure.Message))
		Expect(run.Status.Message).NotTo(ContainSubstring("X-Amz-Signature"))
		Expect(len(run.Status.Message)).To(BeNumerically("<=", 1024))
		Expect(run.Status.Source).To(Equal(&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeBucket}))
	})

	It("counts a fetch failure once with test identity, source type and reason", func() {
		createTest("ff-count", map[string]string{"downlinklabs.io/environment": "prod", "downlinklabs.io/test-suite": "checkout"})
		createWorkflow(makeFetchFailedWorkflow("ff-count-run", "ff-count", string(downlinkv1alpha1.SourceTypeOCI), "Unauthorized"))

		reconcileRun("ff-count-run")
		run := reconcileRun("ff-count-run")

		Expect(fetchFailures(prometheus.Labels{monitoring.LabelTestName: "ff-count", monitoring.LabelTestSuite: "checkout", monitoring.LabelEnvironment: "prod",
			monitoring.LabelSourceType: "oci", monitoring.LabelReason: "Unauthorized"})).To(Equal(1.0))
		Expect(totalFetchFailures()).To(Equal(1))
		Expect(run.Annotations).To(HaveKeyWithValue(fetchFailureObservedAnnotation, observedAnnotationValue))
	})

	It("uses unknown for missing test suite and environment labels", func() {
		createTest("ff-count-unlabelled", nil)
		createWorkflow(makeFetchFailedWorkflow("ff-count-unlabelled-run", "ff-count-unlabelled", string(downlinkv1alpha1.SourceTypeGit), ""))

		reconcileRun("ff-count-unlabelled-run")
		Expect(fetchFailures(prometheus.Labels{monitoring.LabelTestName: "ff-count-unlabelled", monitoring.LabelTestSuite: unknownLabelValue, monitoring.LabelEnvironment: unknownLabelValue,
			monitoring.LabelSourceType: "git", monitoring.LabelReason: "Unknown"})).To(Equal(1.0))
	})

	It("does not count test failures or successes", func() {
		createTest("ff-count-none", nil)
		finishedAt := metav1.NewTime(time.Now())
		createWorkflow(withRunNode(makeCompletedWorkflow("ff-count-none-failed", "ff-count-none", wfv1.WorkflowFailed, &finishedAt),
			wfv1.NodeFailed, "Error (exit code 1)"))
		createWorkflow(makeCompletedWorkflow("ff-count-none-passed", "ff-count-none", wfv1.WorkflowSucceeded, &finishedAt))

		reconcileRun("ff-count-none-failed")
		reconcileRun("ff-count-none-passed")
		Expect(totalFetchFailures()).To(BeZero())
	})
})
