package controller

import (
	"context"
	"strconv"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

var _ = Describe("SyntheticTest inline source ConfigMaps", func() {
	ctx := context.Background()

	reconcileTest := func(st *downlinkv1alpha1.SyntheticTest) {
		r := &SyntheticTestReconciler{
			Client:          k8sClient,
			Scheme:          k8sClient.Scheme(),
			WorkflowBuilder: &DefaultWorkflowBuilder{},
		}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(st)})
		Expect(err).NotTo(HaveOccurred())
	}

	createTest := func(name string) *downlinkv1alpha1.SyntheticTest {
		st := newSyntheticTest(name, downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline})
		Expect(k8sClient.Create(ctx, st)).To(Succeed())
		DeferCleanup(k8sClient.Delete, ctx, st)
		return st
	}

	editInline := func(st *downlinkv1alpha1.SyntheticTest, inline string) {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), st)).To(Succeed())
		st.Spec.Source.Inline = inline
		Expect(k8sClient.Update(ctx, st)).To(Succeed())
	}

	sourceConfigMapNames := func(testName string) []string {
		list := &corev1.ConfigMapList{}
		Expect(k8sClient.List(ctx, list, client.InNamespace(testNamespace),
			client.MatchingLabels{builderpkg.SyntheticTestLabel: testName})).To(Succeed())
		names := make([]string, 0, len(list.Items))
		for _, cm := range list.Items {
			names = append(names, cm.Name)
		}
		return names
	}

	cronWorkflowSourceConfigMap := func(st *downlinkv1alpha1.SyntheticTest) string {
		cw := &wfv1.CronWorkflow{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), cw)).To(Succeed())
		return cw.Spec.WorkflowSpec.Volumes[0].ConfigMap.Name
	}

	configMapExists := func(name string) bool {
		err := k8sClient.Get(ctx, client.ObjectKey{Namespace: testNamespace, Name: name}, &corev1.ConfigMap{})
		if apierrors.IsNotFound(err) {
			return false
		}
		Expect(err).NotTo(HaveOccurred())
		return true
	}

	It("creates an immutable, labelled, owned ConfigMap named after the content", func() {
		st := createTest("inline-src-create")
		reconcileTest(st)

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(st), st)).To(Succeed())
		name := builderpkg.InlineSourceConfigMapName(st.Name, sampleInline)
		cm := &corev1.ConfigMap{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: testNamespace, Name: name}, cm)).To(Succeed())

		Expect(cm.Immutable).To(HaveValue(BeTrue()))
		Expect(cm.Data).To(Equal(map[string]string{"test.spec.ts": sampleInline}))
		Expect(cm.Labels).To(HaveKeyWithValue(builderpkg.SyntheticTestLabel, st.Name))
		Expect(cm.Annotations).To(HaveKeyWithValue(builderpkg.SourceGenerationAnnotation, strconv.FormatInt(st.Generation, 10)))
		Expect(metav1.IsControlledBy(cm, st)).To(BeTrue())
		Expect(cronWorkflowSourceConfigMap(st)).To(Equal(name))
	})

	It("does not create a second ConfigMap when nothing changed", func() {
		st := createTest("inline-src-idempotent")
		reconcileTest(st)
		reconcileTest(st)

		Expect(sourceConfigMapNames(st.Name)).To(ConsistOf(builderpkg.InlineSourceConfigMapName(st.Name, sampleInline)))
	})

	It("switches to a new ConfigMap on edit and keeps the previous one", func() {
		st := createTest("inline-src-edit")
		reconcileTest(st)
		previous := builderpkg.InlineSourceConfigMapName(st.Name, sampleInline)

		edited := sampleInline + "\n// edited"
		editInline(st, edited)
		reconcileTest(st)
		current := builderpkg.InlineSourceConfigMapName(st.Name, edited)

		Expect(cronWorkflowSourceConfigMap(st)).To(Equal(current))
		Expect(sourceConfigMapNames(st.Name)).To(ConsistOf(current, previous))
	})

	It("keeps the current ConfigMap and the two most recent previous ones", func() {
		st := createTest("inline-src-prune")
		reconcileTest(st)
		names := []string{builderpkg.InlineSourceConfigMapName(st.Name, sampleInline)}

		for i := 1; i <= 4; i++ {
			inline := sampleInline + "\n// edit " + strconv.Itoa(i)
			editInline(st, inline)
			reconcileTest(st)
			names = append(names, builderpkg.InlineSourceConfigMapName(st.Name, inline))
		}

		Expect(sourceConfigMapNames(st.Name)).To(ConsistOf(names[4], names[3], names[2]))
	})

	It("deletes the legacy ConfigMap it owns and leaves one it does not own", func() {
		st := createTest("inline-src-legacy")
		other := createTest("inline-src-legacy-other")

		owned := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: st.Name + "-config", Namespace: testNamespace}}
		Expect(ctrl.SetControllerReference(st, owned, k8sClient.Scheme())).To(Succeed())
		Expect(k8sClient.Create(ctx, owned)).To(Succeed())

		foreign := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "inline-src-legacy-x-config", Namespace: testNamespace}}
		Expect(ctrl.SetControllerReference(other, foreign, k8sClient.Scheme())).To(Succeed())
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		DeferCleanup(k8sClient.Delete, ctx, foreign)

		reconcileTest(st)

		Expect(configMapExists(owned.Name)).To(BeFalse())
		Expect(configMapExists(foreign.Name)).To(BeTrue())
	})

	It("never deletes another SyntheticTest's source ConfigMaps", func() {
		neighbour := createTest("inline-src-neighbour")
		reconcileTest(neighbour)
		neighbourName := builderpkg.InlineSourceConfigMapName(neighbour.Name, sampleInline)

		st := createTest("inline-src-busy")
		reconcileTest(st)
		for i := 1; i <= 4; i++ {
			editInline(st, sampleInline+"\n// busy "+strconv.Itoa(i))
			reconcileTest(st)
		}

		Expect(configMapExists(neighbourName)).To(BeTrue())
	})
})
