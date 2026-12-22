package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

var _ = Describe("SyntheticTest with a fetcher-prepared source", func() {
	ctx := context.Background()

	reconcileWith := func(st *downlinkv1alpha1.SyntheticTest, fetcherEnabled bool) {
		r := &SyntheticTestReconciler{
			Client:          k8sClient,
			Scheme:          k8sClient.Scheme(),
			WorkflowBuilder: &DefaultWorkflowBuilder{RunnerImage: testRunnerImage},
			FetcherEnabled:  fetcherEnabled,
		}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(st)})
		Expect(err).NotTo(HaveOccurred())
	}
	reconcileTest := func(st *downlinkv1alpha1.SyntheticTest) { reconcileWith(st, true) }

	get := func(st *downlinkv1alpha1.SyntheticTest) *downlinkv1alpha1.SyntheticTest {
		stored := &downlinkv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), stored)).To(Succeed())
		return stored
	}
	condition := func(st *downlinkv1alpha1.SyntheticTest, condType string) *metav1.Condition {
		return meta.FindStatusCondition(get(st).Status.Conditions, condType)
	}
	cronWorkflow := func(st *downlinkv1alpha1.SyntheticTest) (*wfv1.CronWorkflow, error) {
		cw := &wfv1.CronWorkflow{}
		return cw, k8sClient.Get(ctx, client.ObjectKeyFromObject(st), cw)
	}
	inlineConfigMaps := func(st *downlinkv1alpha1.SyntheticTest) []corev1.ConfigMap {
		list := &corev1.ConfigMapList{}
		Expect(k8sClient.List(ctx, list, client.InNamespace(st.Namespace),
			client.MatchingLabels{builderpkg.SyntheticTestLabel: st.Name})).To(Succeed())
		return list.Items
	}
	createGitTest := func(name string) *downlinkv1alpha1.SyntheticTest {
		st := newSyntheticTest(name, downlinkv1alpha1.SyntheticTestSource{
			Git: &downlinkv1alpha1.GitSource{URL: testGitURL, Ref: testGitRef, Path: "suite"},
		})
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(func() { _ = k8sClient.Delete(ctx, st) })
		return st
	}
	setSource := func(st *downlinkv1alpha1.SyntheticTest, revision string, lastError *downlinkv1alpha1.SourceError) {
		stored := get(st)
		hash := downlinkv1alpha1.ExternalSourceHash(stored.Spec.Source)
		stored.Status.Source = &downlinkv1alpha1.SourceStatus{
			ObservedGeneration: stored.Generation,
			Revision:           revision,
			SourceHash:         hash,
			URL:                fetcherURL(stored.Namespace, stored.Name, revision),
			LastError:          lastError,
		}
		if revision == "" {
			stored.Status.Source.URL = ""
		}
		Expect(k8sClient.Status().Update(ctx, stored)).To(Succeed())
	}
	editRef := func(st *downlinkv1alpha1.SyntheticTest, ref string) {
		stored := get(st)
		stored.Spec.Source.Git.Ref = ref
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
	}

	It("R1: waits for the fetcher before scheduling a git test", func() {
		st := createGitTest("r1-pending")
		reconcileTest(st)

		cond := condition(st, downlinkv1alpha1.ConditionSourceReady)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Status).To(Equal(metav1.ConditionUnknown))
		Expect(cond.Reason).To(Equal(downlinkv1alpha1.ReasonPending))
		_, err := cronWorkflow(st)
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
		Expect(inlineConfigMaps(st)).To(BeEmpty())
	})

	It("R2: schedules a git test pinned to the prepared revision", func() {
		st := createGitTest("r2-ready")
		setSource(st, gitRevision, nil)
		reconcileTest(st)

		cond := condition(st, downlinkv1alpha1.ConditionSourceReady)
		Expect(cond.Status).To(Equal(metav1.ConditionTrue))
		Expect(cond.Message).To(Equal("revision 3f2a9c1d5e8b from ref main"))
		cw, err := cronWorkflow(st)
		Expect(err).NotTo(HaveOccurred())
		Expect(cw.Spec.WorkflowMetadata.Annotations).To(HaveKeyWithValue(builderpkg.SourceRevisionAnnotation, gitRevision))
		Expect(inlineConfigMaps(st)).To(BeEmpty())
	})

	It("R3: re-pins the CronWorkflow when the prepared revision moves", func() {
		st := createGitTest("r3-move")
		setSource(st, gitRevision, nil)
		reconcileTest(st)
		before, err := cronWorkflow(st)
		Expect(err).NotTo(HaveOccurred())

		setSource(st, gitNextRevision, nil)
		reconcileTest(st)

		after, err := cronWorkflow(st)
		Expect(err).NotTo(HaveOccurred())
		Expect(after.Spec.WorkflowMetadata.Annotations).To(HaveKeyWithValue(builderpkg.SourceRevisionAnnotation, gitNextRevision))
		Expect(after.Spec.WorkflowSpec.Templates[0].Inputs.Artifacts[0].HTTP.URL).To(ContainSubstring(gitNextRevision))
		Expect(after.Spec.Schedules).To(Equal(before.Spec.Schedules))
	})

	It("R4: keeps running the last good revision while pulls fail", func() {
		st := createGitTest("r4-last-good")
		failure := &downlinkv1alpha1.SourceError{Reason: downlinkv1alpha1.FetchFailureUnreachable,
			Message: "could not resolve host: example.com", Time: metav1.Now()}
		setSource(st, gitRevision, failure)
		reconcileTest(st)

		cond := condition(st, downlinkv1alpha1.ConditionSourceReady)
		Expect(cond.Status).To(Equal(metav1.ConditionFalse))
		Expect(cond.Reason).To(Equal("Unreachable"))
		Expect(cond.Message).To(HaveSuffix("; still serving last good revision 3f2a9c1d5e8b"))
		cw, err := cronWorkflow(st)
		Expect(err).NotTo(HaveOccurred())
		Expect(cw.Spec.WorkflowMetadata.Annotations).To(HaveKeyWithValue(builderpkg.SourceRevisionAnnotation, gitRevision))
	})

	It("R5/R6: stops scheduling after a source edit until the new declaration is prepared", func() {
		st := createGitTest("r5-edit")
		setSource(st, gitRevision, nil)
		reconcileTest(st)
		oldHash := get(st).Status.Source.SourceHash

		editRef(st, "release")
		reconcileTest(st)

		_, err := cronWorkflow(st)
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
		Expect(condition(st, downlinkv1alpha1.ConditionSourceReady).Reason).To(Equal(downlinkv1alpha1.ReasonPending))
		Expect(get(st).Status.Source.SourceHash).To(Equal(oldHash))

		setSource(st, gitNextRevision, nil)
		reconcileTest(st)

		cw, err := cronWorkflow(st)
		Expect(err).NotTo(HaveOccurred())
		Expect(cw.Spec.WorkflowMetadata.Annotations).To(HaveKeyWithValue(builderpkg.SourceRevisionAnnotation, gitNextRevision))
	})

	It("R7: does not support git when the fetcher is disabled", func() {
		st := createGitTest("r7-disabled")
		setSource(st, gitRevision, nil)
		reconcileWith(st, false)

		supported := condition(st, downlinkv1alpha1.ConditionSourceSupported)
		Expect(supported.Status).To(Equal(metav1.ConditionFalse))
		Expect(supported.Message).To(ContainSubstring("fetcher is not enabled"))
		Expect(condition(st, downlinkv1alpha1.ConditionSourceReady)).To(BeNil())
		_, err := cronWorkflow(st)
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
	})

	It("R8: drops SourceReady and schedules inline after switching from git", func() {
		st := createGitTest("r8-to-inline")
		setSource(st, gitRevision, nil)
		reconcileTest(st)

		stored := get(st)
		stored.Spec.Source = downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline}
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		reconcileTest(st)

		Expect(condition(st, downlinkv1alpha1.ConditionSourceReady)).To(BeNil())
		cw, err := cronWorkflow(st)
		Expect(err).NotTo(HaveOccurred())
		Expect(cw.Spec.WorkflowMetadata.Annotations).To(HaveKeyWithValue(builderpkg.SourceTypeAnnotation, "inline"))
		Expect(inlineConfigMaps(st)).To(HaveLen(1))
	})

	It("R9: creates no inline ConfigMap after switching to git", func() {
		st := newSyntheticTest("r9-to-git", downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline})
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(func() { _ = k8sClient.Delete(ctx, st) })
		reconcileTest(st)
		Expect(inlineConfigMaps(st)).To(HaveLen(1))

		stored := get(st)
		stored.Spec.Source = downlinkv1alpha1.SyntheticTestSource{Git: &downlinkv1alpha1.GitSource{URL: testGitURL, Ref: testGitRef}}
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		setSource(st, gitRevision, nil)
		reconcileTest(st)

		configMaps := inlineConfigMaps(st)
		Expect(configMaps).To(HaveLen(1))
		cw, err := cronWorkflow(st)
		Expect(err).NotTo(HaveOccurred())
		Expect(cw.Spec.WorkflowSpec.Volumes).To(BeEmpty())
	})

	It("R10: leaves inline tests without SourceReady", func() {
		st := newSyntheticTest("r10-inline", downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline})
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(func() { _ = k8sClient.Delete(ctx, st) })
		reconcileTest(st)

		Expect(condition(st, downlinkv1alpha1.ConditionSourceReady)).To(BeNil())
		_, err := cronWorkflow(st)
		Expect(err).NotTo(HaveOccurred())
	})
})
