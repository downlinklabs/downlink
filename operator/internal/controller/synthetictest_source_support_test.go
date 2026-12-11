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
	gridv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

var _ = Describe("SyntheticTest source support", func() {
	ctx := context.Background()

	reconcileTest := func(st *gridv1alpha1.SyntheticTest) {
		r := &SyntheticTestReconciler{
			Client:          k8sClient,
			Scheme:          k8sClient.Scheme(),
			WorkflowBuilder: &DefaultWorkflowBuilder{},
		}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(st)})
		Expect(err).NotTo(HaveOccurred())
	}

	sourceSupportedCondition := func(st *gridv1alpha1.SyntheticTest) *metav1.Condition {
		stored := &gridv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), stored)).To(Succeed())
		cond := meta.FindStatusCondition(stored.Status.Conditions, gridv1alpha1.ConditionSourceSupported)
		Expect(cond).NotTo(BeNil())
		return cond
	}

	cronWorkflowErr := func(st *gridv1alpha1.SyntheticTest) error {
		return k8sClient.Get(ctx, client.ObjectKeyFromObject(st), &wfv1.CronWorkflow{})
	}

	createTest := func(name string, source gridv1alpha1.SyntheticTestSource) *gridv1alpha1.SyntheticTest {
		st := newSyntheticTest(name, source)
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(k8sClient.Delete, ctx, st)
		return st
	}

	switchSource := func(st *gridv1alpha1.SyntheticTest, source gridv1alpha1.SyntheticTestSource) {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), st)).To(Succeed())
		st.Spec.Source = source
		Expect(k8sClient.Update(ctx, st)).To(Succeed())
	}

	It("marks an inline source supported and schedules it", func() {
		st := createTest("support-inline", gridv1alpha1.SyntheticTestSource{Inline: sampleInline})
		reconcileTest(st)

		cond := sourceSupportedCondition(st)
		Expect(cond.Status).To(Equal(metav1.ConditionTrue))
		Expect(cond.Reason).To(Equal(gridv1alpha1.ReasonSupported))
		Expect(cronWorkflowErr(st)).To(Succeed())
	})

	It("marks a git source unsupported and does not schedule it", func() {
		st := createTest("support-git", gridv1alpha1.SyntheticTestSource{
			Git: &gridv1alpha1.GitSource{URL: "https://example.com/r.git"},
		})
		reconcileTest(st)

		cond := sourceSupportedCondition(st)
		Expect(cond.Status).To(Equal(metav1.ConditionFalse))
		Expect(cond.Reason).To(Equal(gridv1alpha1.ReasonUnsupportedSourceType))
		Expect(cond.Message).To(ContainSubstring("git"))
		Expect(apierrors.IsNotFound(cronWorkflowErr(st))).To(BeTrue())

		configMapErr := k8sClient.Get(ctx, client.ObjectKey{Namespace: st.Namespace, Name: st.Name + "-config"}, &corev1.ConfigMap{})
		Expect(apierrors.IsNotFound(configMapErr)).To(BeTrue())
	})

	It("removes the schedule when a test switches from inline to oci", func() {
		st := createTest("support-inline-to-oci", gridv1alpha1.SyntheticTestSource{Inline: sampleInline})
		reconcileTest(st)
		Expect(cronWorkflowErr(st)).To(Succeed())

		switchSource(st, gridv1alpha1.SyntheticTestSource{OCI: &gridv1alpha1.OCISource{Ref: "ghcr.io/a/b:v1"}})
		reconcileTest(st)

		Expect(apierrors.IsNotFound(cronWorkflowErr(st))).To(BeTrue())
		cond := sourceSupportedCondition(st)
		Expect(cond.Status).To(Equal(metav1.ConditionFalse))
		Expect(cond.Message).To(ContainSubstring("oci"))
	})

	It("schedules a test again when it switches from git back to inline", func() {
		st := createTest("support-git-to-inline", gridv1alpha1.SyntheticTestSource{
			Git: &gridv1alpha1.GitSource{URL: "https://example.com/r.git"},
		})
		reconcileTest(st)
		Expect(apierrors.IsNotFound(cronWorkflowErr(st))).To(BeTrue())

		switchSource(st, gridv1alpha1.SyntheticTestSource{Inline: sampleInline})
		reconcileTest(st)

		Expect(sourceSupportedCondition(st).Status).To(Equal(metav1.ConditionTrue))
		Expect(cronWorkflowErr(st)).To(Succeed())
	})
})
