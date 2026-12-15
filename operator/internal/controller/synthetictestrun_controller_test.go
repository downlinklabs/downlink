/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"time"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/internal/monitoring"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

func sampleCount(mfs []*dto.MetricFamily, name string) uint64 {
	for _, mf := range mfs {
		if mf.GetName() == name {
			var total uint64
			for _, m := range mf.GetMetric() {
				total += m.GetHistogram().GetSampleCount()
			}
			return total
		}
	}
	return 0
}

func sampleCountForLabels(mfs []*dto.MetricFamily, labelFilter map[string]string) uint64 {
	for _, mf := range mfs {
		if mf.GetName() != "synthetic_test_duration_seconds" {
			continue
		}
		for _, m := range mf.GetMetric() {
			if labelsMatch(m.GetLabel(), labelFilter) {
				return m.GetHistogram().GetSampleCount()
			}
		}
	}
	return 0
}

func labelsMatch(pairs []*dto.LabelPair, want map[string]string) bool {
	got := make(map[string]string, len(pairs))
	for _, p := range pairs {
		got[p.GetName()] = p.GetValue()
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

func newTestRegistry() (*prometheus.Registry, *prometheus.HistogramVec) {
	reg := prometheus.NewRegistry()
	h := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "synthetic_test_duration_seconds",
		Help:    "End-to-end duration of synthetic test runs in seconds",
		Buckets: []float64{1, 5, 10, 30, 60, 120, 300},
	}, monitoring.ProbeLabelNames)
	reg.MustRegister(h)
	return reg, h
}

func makeCompletedWorkflow(name, testName string, phase wfv1.WorkflowPhase, finishedAt *metav1.Time) *wfv1.Workflow {
	wf := &wfv1.Workflow{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testNamespace,
			Labels: map[string]string{
				builderpkg.SyntheticTestLabel: testName,
			},
		},
		Status: wfv1.WorkflowStatus{
			Phase:     phase,
			StartedAt: metav1.NewTime(time.Now().Add(-10 * time.Second)),
		},
	}
	if finishedAt != nil {
		wf.Status.FinishedAt = *finishedAt
	}
	return wf
}

// makeWorkflowWithS3Artifact builds a minimal Workflow with a playwright-report S3 artifact
// at the given bucket/key — used to verify artifactURL extraction without envtest.
func makeWorkflowWithS3Artifact(name, bucket, key string) *wfv1.Workflow {
	return &wfv1.Workflow{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: wfv1.WorkflowStatus{
			Nodes: wfv1.Nodes{
				name: wfv1.NodeStatus{
					Outputs: &wfv1.Outputs{
						Artifacts: wfv1.Artifacts{
							{
								Name: "playwright-report",
								ArtifactLocation: wfv1.ArtifactLocation{
									S3: &wfv1.S3Artifact{
										S3Bucket: wfv1.S3Bucket{Bucket: bucket},
										Key:      key,
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

var _ = Describe("artifactURL", func() {
	It("extracts s3:// URL from a workflow with an S3 artifact", func() {
		wf := makeWorkflowWithS3Artifact("run-abc123", "my-bucket", "httbin-synthetic/run-abc123/playwright-report")
		Expect(artifactURL(wf)).To(Equal("s3://my-bucket/httbin-synthetic/run-abc123/playwright-report"))
	})

	It("returns empty string when no playwright-report artifact exists", func() {
		wf := &wfv1.Workflow{
			ObjectMeta: metav1.ObjectMeta{Name: "run-xyz"},
			Status:     wfv1.WorkflowStatus{},
		}
		Expect(artifactURL(wf)).To(BeEmpty())
	})

	It("produces unique URLs for two runs of the same test", func() {
		wf1 := makeWorkflowWithS3Artifact(
			"httbin-synthetic-aaa111",
			"my-bucket",
			"httbin-synthetic/httbin-synthetic-aaa111/playwright-report",
		)
		wf2 := makeWorkflowWithS3Artifact(
			"httbin-synthetic-bbb222",
			"my-bucket",
			"httbin-synthetic/httbin-synthetic-bbb222/playwright-report",
		)
		url1 := artifactURL(wf1)
		url2 := artifactURL(wf2)
		Expect(url1).NotTo(BeEmpty())
		Expect(url2).NotTo(BeEmpty())
		Expect(url1).NotTo(Equal(url2))
	})
})

var _ = Describe("SyntheticTestRun Controller", func() {
	Context("When reconciling a resource", func() {
		const resourceName = "test-resource"

		ctx := context.Background()

		typeNamespacedName := types.NamespacedName{
			Name:      resourceName,
			Namespace: testNamespace,
		}
		synthetictestrun := &downlinkv1alpha1.SyntheticTestRun{}

		BeforeEach(func() {
			By("creating the custom resource for the Kind SyntheticTestRun")
			err := k8sClient.Get(ctx, typeNamespacedName, synthetictestrun)
			if err != nil && errors.IsNotFound(err) {
				resource := &downlinkv1alpha1.SyntheticTestRun{
					ObjectMeta: metav1.ObjectMeta{
						Name:      resourceName,
						Namespace: testNamespace,
					},
					// TODO(user): Specify other spec details if needed.
				}
				Expect(k8sClient.Create(ctx, resource)).To(Succeed())
			}
		})

		AfterEach(func() {
			// TODO(user): Cleanup logic after each test, like removing the resource instance.
			resource := &downlinkv1alpha1.SyntheticTestRun{}
			err := k8sClient.Get(ctx, typeNamespacedName, resource)
			Expect(err).NotTo(HaveOccurred())

			By("Cleanup the specific resource instance SyntheticTestRun")
			Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
		})
		It("should successfully reconcile the resource", func() {
			By("Reconciling the created resource")
			controllerReconciler := &SyntheticTestRunReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())
			// TODO(user): Add more specific assertions depending on your controller's reconciliation logic.
			// Example: If you expect a certain status condition after reconciliation, verify it here.
		})
	})
})

var _ = Describe("SyntheticTestRun histogram emission", func() {
	ctx := context.Background()
	const ns = testNamespace

	// T005: Succeeded workflow → 1 sample under status="passed"
	Context("when a Succeeded workflow completes", func() {
		const stName = "probe-metric-t005"
		const wfName = "probe-metric-t005-run"

		BeforeEach(func() {
			st := &downlinkv1alpha1.SyntheticTest{
				ObjectMeta: metav1.ObjectMeta{Name: stName, Namespace: ns},
				Spec: downlinkv1alpha1.SyntheticTestSpec{
					Schedule: testSchedule, Entrypoint: testEntrypoint,
					Source: downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline},
				},
			}
			Expect(k8sClient.Create(ctx, st)).To(Succeed())

			finishedAt := metav1.NewTime(time.Now())
			wf := makeCompletedWorkflow(wfName, stName, wfv1.WorkflowSucceeded, &finishedAt)
			Expect(k8sClient.Create(ctx, wf)).To(Succeed())
			wf.Status = wfv1.WorkflowStatus{
				Phase:      wfv1.WorkflowSucceeded,
				StartedAt:  metav1.NewTime(time.Now().Add(-10 * time.Second)),
				FinishedAt: finishedAt,
			}
			Expect(k8sClient.Update(ctx, wf)).To(Succeed())
		})

		AfterEach(func() {
			wf := &wfv1.Workflow{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, wf); err == nil {
				Expect(k8sClient.Delete(ctx, wf)).To(Succeed())
			}
			run := &downlinkv1alpha1.SyntheticTestRun{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, run); err == nil {
				Expect(k8sClient.Delete(ctx, run)).To(Succeed())
			}
			st := &downlinkv1alpha1.SyntheticTest{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: stName, Namespace: ns}, st); err == nil {
				Expect(k8sClient.Delete(ctx, st)).To(Succeed())
			}
		})

		It("observes exactly 1 sample under status=passed", func() {
			reg, h := newTestRegistry()
			r := &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h}

			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: wfName, Namespace: ns}})
			Expect(err).NotTo(HaveOccurred())

			mfs, err := reg.Gather()
			Expect(err).NotTo(HaveOccurred())
			Expect(sampleCountForLabels(mfs, map[string]string{monitoring.LabelStatus: "passed"})).To(Equal(uint64(1)))
		})
	})

	// T006: Failed workflow → 1 sample under status="failed", 0 under status="passed"
	Context("when a Failed workflow completes", func() {
		const stName = "probe-metric-t006"
		const wfName = "probe-metric-t006-run"

		BeforeEach(func() {
			st := &downlinkv1alpha1.SyntheticTest{
				ObjectMeta: metav1.ObjectMeta{Name: stName, Namespace: ns},
				Spec: downlinkv1alpha1.SyntheticTestSpec{
					Schedule: testSchedule, Entrypoint: testEntrypoint,
					Source: downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline},
				},
			}
			Expect(k8sClient.Create(ctx, st)).To(Succeed())

			finishedAt := metav1.NewTime(time.Now())
			wf := makeCompletedWorkflow(wfName, stName, wfv1.WorkflowFailed, &finishedAt)
			Expect(k8sClient.Create(ctx, wf)).To(Succeed())
			wf.Status = wfv1.WorkflowStatus{
				Phase:      wfv1.WorkflowFailed,
				StartedAt:  metav1.NewTime(time.Now().Add(-10 * time.Second)),
				FinishedAt: finishedAt,
			}
			Expect(k8sClient.Update(ctx, wf)).To(Succeed())
		})

		AfterEach(func() {
			wf := &wfv1.Workflow{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, wf); err == nil {
				Expect(k8sClient.Delete(ctx, wf)).To(Succeed())
			}
			run := &downlinkv1alpha1.SyntheticTestRun{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, run); err == nil {
				Expect(k8sClient.Delete(ctx, run)).To(Succeed())
			}
			st := &downlinkv1alpha1.SyntheticTest{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: stName, Namespace: ns}, st); err == nil {
				Expect(k8sClient.Delete(ctx, st)).To(Succeed())
			}
		})

		It("observes 1 sample under status=failed and 0 under status=passed", func() {
			reg, h := newTestRegistry()
			r := &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h}

			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: wfName, Namespace: ns}})
			Expect(err).NotTo(HaveOccurred())

			mfs, err := reg.Gather()
			Expect(err).NotTo(HaveOccurred())
			Expect(sampleCountForLabels(mfs, map[string]string{monitoring.LabelStatus: "failed"})).To(Equal(uint64(1)))
			Expect(sampleCountForLabels(mfs, map[string]string{monitoring.LabelStatus: "passed"})).To(Equal(uint64(0)))
		})
	})

	// T007: Re-reconcile with existing annotation → count stays at 1
	Context("when a run already has the probe-metric-observed annotation", func() {
		const stName = "probe-metric-t007"
		const wfName = "probe-metric-t007-run"

		BeforeEach(func() {
			st := &downlinkv1alpha1.SyntheticTest{
				ObjectMeta: metav1.ObjectMeta{Name: stName, Namespace: ns},
				Spec: downlinkv1alpha1.SyntheticTestSpec{
					Schedule: testSchedule, Entrypoint: testEntrypoint,
					Source: downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline},
				},
			}
			Expect(k8sClient.Create(ctx, st)).To(Succeed())

			finishedAt := metav1.NewTime(time.Now())
			wf := makeCompletedWorkflow(wfName, stName, wfv1.WorkflowSucceeded, &finishedAt)
			Expect(k8sClient.Create(ctx, wf)).To(Succeed())
			wf.Status = wfv1.WorkflowStatus{
				Phase:      wfv1.WorkflowSucceeded,
				StartedAt:  metav1.NewTime(time.Now().Add(-10 * time.Second)),
				FinishedAt: finishedAt,
			}
			Expect(k8sClient.Update(ctx, wf)).To(Succeed())
		})

		AfterEach(func() {
			wf := &wfv1.Workflow{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, wf); err == nil {
				Expect(k8sClient.Delete(ctx, wf)).To(Succeed())
			}
			run := &downlinkv1alpha1.SyntheticTestRun{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, run); err == nil {
				Expect(k8sClient.Delete(ctx, run)).To(Succeed())
			}
			st := &downlinkv1alpha1.SyntheticTest{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: stName, Namespace: ns}, st); err == nil {
				Expect(k8sClient.Delete(ctx, st)).To(Succeed())
			}
		})

		It("does not increment histogram count on re-reconcile", func() {
			reg, h := newTestRegistry()
			r := &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h}

			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: wfName, Namespace: ns}})
			Expect(err).NotTo(HaveOccurred())

			mfs, err := reg.Gather()
			Expect(err).NotTo(HaveOccurred())
			Expect(sampleCount(mfs, "synthetic_test_duration_seconds")).To(Equal(uint64(1)))

			// Second reconcile — annotation is set, count must not increase
			_, err = r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: wfName, Namespace: ns}})
			Expect(err).NotTo(HaveOccurred())

			mfs, err = reg.Gather()
			Expect(err).NotTo(HaveOccurred())
			Expect(sampleCount(mfs, "synthetic_test_duration_seconds")).To(Equal(uint64(1)))
		})
	})

	// T012: SyntheticTest with environment label → histogram carries that environment value
	Context("when a SyntheticTest has an environment label", func() {
		const stName = "probe-metric-t012"
		const wfName = "probe-metric-t012-run"

		BeforeEach(func() {
			st := &downlinkv1alpha1.SyntheticTest{
				ObjectMeta: metav1.ObjectMeta{
					Name: stName, Namespace: ns,
					Labels: map[string]string{"downlinklabs.io/environment": "production"},
				},
				Spec: downlinkv1alpha1.SyntheticTestSpec{
					Schedule: testSchedule, Entrypoint: testEntrypoint,
					Source: downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline},
				},
			}
			Expect(k8sClient.Create(ctx, st)).To(Succeed())

			finishedAt := metav1.NewTime(time.Now())
			wf := makeCompletedWorkflow(wfName, stName, wfv1.WorkflowSucceeded, &finishedAt)
			Expect(k8sClient.Create(ctx, wf)).To(Succeed())
			wf.Status = wfv1.WorkflowStatus{
				Phase:      wfv1.WorkflowSucceeded,
				StartedAt:  metav1.NewTime(time.Now().Add(-10 * time.Second)),
				FinishedAt: finishedAt,
			}
			Expect(k8sClient.Update(ctx, wf)).To(Succeed())
		})

		AfterEach(func() {
			wf := &wfv1.Workflow{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, wf); err == nil {
				Expect(k8sClient.Delete(ctx, wf)).To(Succeed())
			}
			run := &downlinkv1alpha1.SyntheticTestRun{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, run); err == nil {
				Expect(k8sClient.Delete(ctx, run)).To(Succeed())
			}
			st := &downlinkv1alpha1.SyntheticTest{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: stName, Namespace: ns}, st); err == nil {
				Expect(k8sClient.Delete(ctx, st)).To(Succeed())
			}
		})

		It("carries environment=production on the histogram observation", func() {
			reg, h := newTestRegistry()
			r := &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h}

			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: wfName, Namespace: ns}})
			Expect(err).NotTo(HaveOccurred())

			mfs, err := reg.Gather()
			Expect(err).NotTo(HaveOccurred())
			Expect(sampleCountForLabels(mfs, map[string]string{monitoring.LabelEnvironment: "production"})).To(Equal(uint64(1)))
		})
	})

	// T013: SyntheticTest with no environment label → histogram carries environment="unknown"
	Context("when a SyntheticTest has no environment label", func() {
		const stName = "probe-metric-t013"
		const wfName = "probe-metric-t013-run"

		BeforeEach(func() {
			st := &downlinkv1alpha1.SyntheticTest{
				ObjectMeta: metav1.ObjectMeta{Name: stName, Namespace: ns},
				Spec: downlinkv1alpha1.SyntheticTestSpec{
					Schedule: testSchedule, Entrypoint: testEntrypoint,
					Source: downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline},
				},
			}
			Expect(k8sClient.Create(ctx, st)).To(Succeed())

			finishedAt := metav1.NewTime(time.Now())
			wf := makeCompletedWorkflow(wfName, stName, wfv1.WorkflowSucceeded, &finishedAt)
			Expect(k8sClient.Create(ctx, wf)).To(Succeed())
			wf.Status = wfv1.WorkflowStatus{
				Phase:      wfv1.WorkflowSucceeded,
				StartedAt:  metav1.NewTime(time.Now().Add(-10 * time.Second)),
				FinishedAt: finishedAt,
			}
			Expect(k8sClient.Update(ctx, wf)).To(Succeed())
		})

		AfterEach(func() {
			wf := &wfv1.Workflow{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, wf); err == nil {
				Expect(k8sClient.Delete(ctx, wf)).To(Succeed())
			}
			run := &downlinkv1alpha1.SyntheticTestRun{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, run); err == nil {
				Expect(k8sClient.Delete(ctx, run)).To(Succeed())
			}
			st := &downlinkv1alpha1.SyntheticTest{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: stName, Namespace: ns}, st); err == nil {
				Expect(k8sClient.Delete(ctx, st)).To(Succeed())
			}
		})

		It("carries environment=unknown on the histogram observation", func() {
			reg, h := newTestRegistry()
			r := &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h}

			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: wfName, Namespace: ns}})
			Expect(err).NotTo(HaveOccurred())

			mfs, err := reg.Gather()
			Expect(err).NotTo(HaveOccurred())
			Expect(sampleCountForLabels(mfs, map[string]string{monitoring.LabelEnvironment: "unknown"})).To(Equal(uint64(1)))
		})
	})

	// T014: SyntheticTest with test-suite label → histogram carries that test_suite value
	Context("when a SyntheticTest has a test-suite label", func() {
		const stName = "probe-metric-t014"
		const wfName = "probe-metric-t014-run"

		BeforeEach(func() {
			st := &downlinkv1alpha1.SyntheticTest{
				ObjectMeta: metav1.ObjectMeta{
					Name: stName, Namespace: ns,
					Labels: map[string]string{"downlinklabs.io/test-suite": "checkout-flows"},
				},
				Spec: downlinkv1alpha1.SyntheticTestSpec{
					Schedule: testSchedule, Entrypoint: testEntrypoint,
					Source: downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline},
				},
			}
			Expect(k8sClient.Create(ctx, st)).To(Succeed())

			finishedAt := metav1.NewTime(time.Now())
			wf := makeCompletedWorkflow(wfName, stName, wfv1.WorkflowSucceeded, &finishedAt)
			Expect(k8sClient.Create(ctx, wf)).To(Succeed())
			wf.Status = wfv1.WorkflowStatus{
				Phase:      wfv1.WorkflowSucceeded,
				StartedAt:  metav1.NewTime(time.Now().Add(-10 * time.Second)),
				FinishedAt: finishedAt,
			}
			Expect(k8sClient.Update(ctx, wf)).To(Succeed())
		})

		AfterEach(func() {
			wf := &wfv1.Workflow{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, wf); err == nil {
				Expect(k8sClient.Delete(ctx, wf)).To(Succeed())
			}
			run := &downlinkv1alpha1.SyntheticTestRun{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, run); err == nil {
				Expect(k8sClient.Delete(ctx, run)).To(Succeed())
			}
			st := &downlinkv1alpha1.SyntheticTest{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: stName, Namespace: ns}, st); err == nil {
				Expect(k8sClient.Delete(ctx, st)).To(Succeed())
			}
		})

		It("carries test_suite=checkout-flows on the histogram observation", func() {
			reg, h := newTestRegistry()
			r := &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h}

			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: wfName, Namespace: ns}})
			Expect(err).NotTo(HaveOccurred())

			mfs, err := reg.Gather()
			Expect(err).NotTo(HaveOccurred())
			Expect(sampleCountForLabels(mfs, map[string]string{monitoring.LabelTestSuite: "checkout-flows"})).To(Equal(uint64(1)))
		})
	})

	// T008: Workflow with nil FinishedAt → reconcile without error, count stays 0
	Context("when a workflow has no FinishedAt timestamp", func() {
		const stName = "probe-metric-t008"
		const wfName = "probe-metric-t008-run"

		BeforeEach(func() {
			st := &downlinkv1alpha1.SyntheticTest{
				ObjectMeta: metav1.ObjectMeta{Name: stName, Namespace: ns},
				Spec: downlinkv1alpha1.SyntheticTestSpec{
					Schedule: testSchedule, Entrypoint: testEntrypoint,
					Source: downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline},
				},
			}
			Expect(k8sClient.Create(ctx, st)).To(Succeed())

			// No FinishedAt — zero metav1.Time
			wf := makeCompletedWorkflow(wfName, stName, wfv1.WorkflowSucceeded, nil)
			Expect(k8sClient.Create(ctx, wf)).To(Succeed())
			wf.Status = wfv1.WorkflowStatus{
				Phase:     wfv1.WorkflowSucceeded,
				StartedAt: metav1.NewTime(time.Now().Add(-10 * time.Second)),
				// FinishedAt intentionally zero
			}
			Expect(k8sClient.Update(ctx, wf)).To(Succeed())
		})

		AfterEach(func() {
			wf := &wfv1.Workflow{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, wf); err == nil {
				Expect(k8sClient.Delete(ctx, wf)).To(Succeed())
			}
			run := &downlinkv1alpha1.SyntheticTestRun{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: wfName, Namespace: ns}, run); err == nil {
				Expect(k8sClient.Delete(ctx, run)).To(Succeed())
			}
			st := &downlinkv1alpha1.SyntheticTest{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: stName, Namespace: ns}, st); err == nil {
				Expect(k8sClient.Delete(ctx, st)).To(Succeed())
			}
		})

		It("completes without error and leaves histogram count at 0", func() {
			reg, h := newTestRegistry()
			r := &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h}

			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: wfName, Namespace: ns}})
			Expect(err).NotTo(HaveOccurred())

			mfs, err := reg.Gather()
			Expect(err).NotTo(HaveOccurred())
			Expect(sampleCount(mfs, "synthetic_test_duration_seconds")).To(Equal(uint64(0)))
		})
	})
})

func makeCompletedWorkflowWithSource(name, testName string, phase wfv1.WorkflowPhase, revision string, withPodNode bool) *wfv1.Workflow {
	finishedAt := metav1.NewTime(time.Now())
	wf := makeCompletedWorkflow(name, testName, phase, &finishedAt)
	wf.Annotations = map[string]string{builderpkg.SourceTypeAnnotation: string(downlinkv1alpha1.SourceTypeInline)}
	if revision != "" {
		wf.Annotations[builderpkg.SourceRevisionAnnotation] = revision
	}
	if withPodNode {
		wf.Status.Nodes = wfv1.Nodes{name: wfv1.NodeStatus{ID: name, Name: name, Type: wfv1.NodeTypePod, Phase: wfv1.NodePhase(phase)}}
	}
	return wf
}

var _ = Describe("SyntheticTestRun source revision", func() {
	ctx := context.Background()
	const ns = testNamespace
	revision := builderpkg.InlineRevision(sampleInline)

	createTest := func(name string) {
		st := newSyntheticTest(name, downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline})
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

	reconcileRun := func(name string) *downlinkv1alpha1.SyntheticTestRun {
		_, h := newTestRegistry()
		r := &SyntheticTestRunReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), ProbeHistogram: h}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: name, Namespace: ns}})
		Expect(err).NotTo(HaveOccurred())
		run := &downlinkv1alpha1.SyntheticTestRun{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: ns}, run)).To(Succeed())
		return run
	}

	It("records the inline type and revision for a succeeded run", func() {
		createTest("src-rev-succeeded")
		createWorkflow(makeCompletedWorkflowWithSource("src-rev-succeeded-run", "src-rev-succeeded", wfv1.WorkflowSucceeded, revision, true))

		run := reconcileRun("src-rev-succeeded-run")
		Expect(run.Status.Source).To(Equal(&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeInline, Revision: revision}))
	})

	It("records the revision for a failed run whose content was placed", func() {
		createTest("src-rev-failed")
		createWorkflow(makeCompletedWorkflowWithSource("src-rev-failed-run", "src-rev-failed", wfv1.WorkflowFailed, revision, true))

		run := reconcileRun("src-rev-failed-run")
		Expect(run.Status.Source).To(Equal(&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeInline, Revision: revision}))
	})

	It("leaves the revision empty when the run ended before any pod existed", func() {
		createTest("src-rev-no-pod")
		createWorkflow(makeCompletedWorkflowWithSource("src-rev-no-pod-run", "src-rev-no-pod", wfv1.WorkflowFailed, revision, false))

		run := reconcileRun("src-rev-no-pod-run")
		Expect(run.Status.Source).To(Equal(&downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeInline}))
	})

	It("records no source for a workflow created before source tracking", func() {
		createTest("src-rev-legacy")
		finishedAt := metav1.NewTime(time.Now())
		createWorkflow(makeCompletedWorkflow("src-rev-legacy-run", "src-rev-legacy", wfv1.WorkflowSucceeded, &finishedAt))

		run := reconcileRun("src-rev-legacy-run")
		Expect(run.Status.Source).To(BeNil())
	})

	It("keeps the same source on re-reconcile", func() {
		createTest("src-rev-idempotent")
		createWorkflow(makeCompletedWorkflowWithSource("src-rev-idempotent-run", "src-rev-idempotent", wfv1.WorkflowSucceeded, revision, true))

		first := reconcileRun("src-rev-idempotent-run")
		second := reconcileRun("src-rev-idempotent-run")
		Expect(second.Status.Source).To(Equal(first.Status.Source))
		Expect(second.Status.Source.Revision).To(Equal(revision))
	})
})
