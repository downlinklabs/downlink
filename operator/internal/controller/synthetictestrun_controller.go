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
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/internal/monitoring"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

// +kubebuilder:rbac:groups=downlinklabs.io,resources=synthetictests,verbs=get;list;watch
// +kubebuilder:rbac:groups=downlinklabs.io,resources=synthetictests/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=downlinklabs.io,resources=synthetictestruns,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=downlinklabs.io,resources=synthetictestruns/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=downlinklabs.io,resources=synthetictestruns/finalizers,verbs=update
// +kubebuilder:rbac:groups=argoproj.io,resources=workflows,verbs=get;list;watch

type SyntheticTestRunReconciler struct {
	client.Client
	Scheme              *runtime.Scheme
	ProbeHistogram      prometheus.ObserverVec
	FetchFailureCounter interface {
		With(prometheus.Labels) prometheus.Counter
	}
}

const (
	probeMetricObservedAnnotation  = "downlinklabs.io/probe-metric-observed"
	fetchFailureObservedAnnotation = "downlinklabs.io/fetch-failure-observed"
	observedAnnotationValue        = "true"
	unknownLabelValue              = "unknown"
)

func (r *SyntheticTestRunReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	workflow := &wfv1.Workflow{}
	if err := r.Get(ctx, req.NamespacedName, workflow); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !workflow.Status.Phase.Completed() {
		return ctrl.Result{}, nil
	}

	testName := workflow.Labels[builderpkg.SyntheticTestLabel]

	syntheticTest := &downlinkv1alpha1.SyntheticTest{}
	if err := r.Get(ctx, types.NamespacedName{Name: testName, Namespace: workflow.Namespace}, syntheticTest); err != nil {
		// If the SyntheticTest is gone, nothing to own — skip silently
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	run := &downlinkv1alpha1.SyntheticTestRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      workflow.Name,
			Namespace: workflow.Namespace,
		},
		Spec: downlinkv1alpha1.SyntheticTestRunSpec{
			Name:         testName,
			WorkflowName: workflow.Name,
			StartedAt:    &workflow.Status.StartedAt,
		},
	}

	if err := ctrl.SetControllerReference(syntheticTest, run, r.Scheme); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.Create(ctx, run); err != nil {
		if !errors.IsAlreadyExists(err) {
			return ctrl.Result{}, err
		}
		// Object already exists — Get it to obtain the current ResourceVersion for the status update.
		if err := r.Get(ctx, types.NamespacedName{Name: run.Name, Namespace: run.Namespace}, run); err != nil {
			return ctrl.Result{}, err
		}
	}
	// run is now either the just-created object (populated by the API server response) or the fetched existing one.

	fetchFailure := classifyFetchFailure(workflow)
	run.Status.Phase = string(workflow.Status.Phase)
	run.Status.Message = workflow.Status.Message
	run.Status.FetchFailure = fetchFailure
	if fetchFailure != nil {
		run.Status.Phase = downlinkv1alpha1.PhaseSourceFetchFailed
		run.Status.Message = fetchFailure.Message
	}
	if !workflow.Status.FinishedAt.IsZero() {
		t := workflow.Status.FinishedAt.DeepCopy()
		run.Status.FinishedAt = t
	}
	if url := artifactURL(workflow); url != "" {
		run.Status.ArtifactURL = url
	}
	run.Status.Source = resolveRunSource(workflow)

	if err := r.Status().Update(ctx, run); err != nil {
		return ctrl.Result{}, err
	}

	status := "failed"
	if workflow.Status.Phase == wfv1.WorkflowSucceeded {
		status = "passed"
	}
	environment := syntheticTest.Labels["downlinklabs.io/environment"]
	if environment == "" {
		environment = unknownLabelValue
	}
	testSuite := syntheticTest.Labels["downlinklabs.io/test-suite"]
	if testSuite == "" {
		testSuite = unknownLabelValue
	}
	if fetchFailure != nil {
		if err := r.observeFetchFailure(ctx, run, testName, testSuite, environment); err != nil {
			return ctrl.Result{}, err
		}
	} else if err := r.observeProbeMetric(ctx, run, testName, testSuite, status, environment); err != nil {
		return ctrl.Result{}, err
	}

	// Propagate last-run summary onto the parent SyntheticTest status so the
	// presentation API can serve it without querying individual SyntheticTestRuns.
	patch := client.MergeFrom(syntheticTest.DeepCopy())
	syntheticTest.Status.LastRunPhase = run.Status.Phase
	if run.Status.FinishedAt != nil {
		syntheticTest.Status.LastRunAt = run.Status.FinishedAt
	} else if run.Spec.StartedAt != nil {
		syntheticTest.Status.LastRunAt = run.Spec.StartedAt
	}
	if err := r.Status().Patch(ctx, syntheticTest, patch); err != nil {
		return ctrl.Result{}, err
	}

	log.Info("reconciled SyntheticTestRun", "workflow", workflow.Name, "phase", workflow.Status.Phase)
	return ctrl.Result{}, nil
}

func artifactURL(workflow *wfv1.Workflow) string {
	for _, node := range workflow.Status.Nodes {
		if node.Outputs == nil {
			continue
		}
		for _, a := range node.Outputs.Artifacts {
			if a.Name != "playwright-report" {
				continue
			}
			if a.S3 != nil {
				return fmt.Sprintf("s3://%s/%s", a.S3.Bucket, a.S3.Key)
			}
			if a.GCS != nil {
				return fmt.Sprintf("gs://%s/%s", a.GCS.Bucket, a.GCS.Key)
			}
			if a.Azure != nil {
				return fmt.Sprintf("%s/%s/%s",
					a.Azure.Endpoint, a.Azure.Container, a.Azure.Blob)
			}
			if a.OSS != nil {
				return fmt.Sprintf("oss://%s/%s", a.OSS.Bucket, a.OSS.Key)
			}
		}
	}
	return ""
}

func (r *SyntheticTestRunReconciler) observeFetchFailure(ctx context.Context, run *downlinkv1alpha1.SyntheticTestRun, testName, testSuite, environment string) error {
	if run.Annotations[fetchFailureObservedAnnotation] == observedAnnotationValue {
		return nil
	}
	sourceType := ""
	if run.Status.Source != nil {
		sourceType = string(run.Status.Source.Type)
	}
	r.FetchFailureCounter.With(prometheus.Labels{
		monitoring.LabelTestName:    testName,
		monitoring.LabelTestSuite:   testSuite,
		monitoring.LabelEnvironment: environment,
		monitoring.LabelSourceType:  sourceType,
		monitoring.LabelReason:      string(run.Status.FetchFailure.Reason),
	}).Inc()
	return r.markObserved(ctx, run, fetchFailureObservedAnnotation)
}

func (r *SyntheticTestRunReconciler) observeProbeMetric(ctx context.Context, run *downlinkv1alpha1.SyntheticTestRun, testName, testSuite, status, environment string) error {
	if run.Annotations[probeMetricObservedAnnotation] == observedAnnotationValue {
		return nil
	}
	if run.Status.FinishedAt == nil || run.Spec.StartedAt == nil {
		return nil
	}
	duration := run.Status.FinishedAt.Sub(run.Spec.StartedAt.Time).Seconds()
	r.ProbeHistogram.With(prometheus.Labels{
		monitoring.LabelTestName:    testName,
		monitoring.LabelTestSuite:   testSuite,
		monitoring.LabelStatus:      status,
		monitoring.LabelEnvironment: environment,
	}).Observe(duration)
	return r.markObserved(ctx, run, probeMetricObservedAnnotation)
}

func (r *SyntheticTestRunReconciler) markObserved(ctx context.Context, run *downlinkv1alpha1.SyntheticTestRun, annotation string) error {
	patch := client.MergeFrom(run.DeepCopy())
	if run.Annotations == nil {
		run.Annotations = make(map[string]string)
	}
	run.Annotations[annotation] = observedAnnotationValue
	return r.Patch(ctx, run, patch)
}

func (r *SyntheticTestRunReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&wfv1.Workflow{}, builder.WithPredicates(
			predicate.NewPredicateFuncs(
				func(object client.Object) bool {
					labels := object.GetLabels()
					_, ok := labels[builderpkg.SyntheticTestLabel]
					return ok
				},
			),
		)).
		Named("synthetictestrun").
		Complete(r)
}
