package builder

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

const (
	DefaultName        = "playwright"
	SyntheticTestLabel = "downlinklabs.io/synthetic-test"
	PushgatewayURLEnv  = "PUSHGATEWAY_URL"
	testsMountPath     = "/app/tests"
)

var DefaultCommand = []string{"npx", "playwright", "test"}

var (
	ErrUnsupportedSource = errors.New("source type cannot be run by this version")
	ErrSourceNotReady    = errors.New("source has not been prepared by the fetcher yet")
)

const TestsArtifactName = "tests"

func requireRunnableSource(test *downlinkv1alpha1.SyntheticTest) error {
	switch sourceType := test.Spec.Source.Type(); sourceType {
	case downlinkv1alpha1.SourceTypeInline:
		return nil
	case downlinkv1alpha1.SourceTypeGit:
		if source := test.Status.Source; source == nil || source.Revision == "" || source.URL == "" {
			return fmt.Errorf("SyntheticTest %s/%s: %w", test.Namespace, test.Name, ErrSourceNotReady)
		}
		return nil
	default:
		return fmt.Errorf("SyntheticTest %s/%s: source type %q: %w",
			test.Namespace, test.Name, sourceType, ErrUnsupportedSource)
	}
}

func sourceAnnotations(test *downlinkv1alpha1.SyntheticTest) map[string]string {
	sourceType := test.Spec.Source.Type()
	annotations := map[string]string{SourceTypeAnnotation: string(sourceType)}
	switch sourceType {
	case downlinkv1alpha1.SourceTypeInline:
		annotations[SourceRevisionAnnotation] = InlineRevision(test.Spec.Source.Inline)
	case downlinkv1alpha1.SourceTypeGit:
		annotations[SourceRevisionAnnotation] = test.Status.Source.Revision
	}
	return annotations
}

func serviceAccountName(test *downlinkv1alpha1.SyntheticTest) string {
	if test.Spec.ServiceAccountName != nil && *test.Spec.ServiceAccountName != "" {
		return *test.Spec.ServiceAccountName
	}
	return test.Name
}

// Implementations must be safe to call concurrently on the same instance.
type WorkflowBuilder interface {
	BuildCronWorkflow(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) (*wfv1.CronWorkflow, error)
	BuildWorkflow(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) (*wfv1.Workflow, error)
}

type DefaultWorkflowBuilder struct {
	RunnerImage    string
	PushgatewayURL string
}

func (b *DefaultWorkflowBuilder) BuildCronWorkflow(
	_ context.Context, test *downlinkv1alpha1.SyntheticTest,
) (*wfv1.CronWorkflow, error) {
	if err := requireRunnableSource(test); err != nil {
		return nil, err
	}
	if test.Spec.Schedule == "" {
		return nil, fmt.Errorf("SyntheticTest %s/%s: spec.schedule is required for a CronWorkflow", test.Namespace, test.Name)
	}

	workflowSpec := b.buildWorkflowSpec(test)

	return &wfv1.CronWorkflow{
		ObjectMeta: metav1.ObjectMeta{
			Name:      test.Name,
			Namespace: test.Namespace,
			Labels: map[string]string{
				SyntheticTestLabel: test.Name,
			},
		},
		Spec: wfv1.CronWorkflowSpec{
			Schedules: []string{test.Spec.Schedule},
			WorkflowMetadata: &metav1.ObjectMeta{
				Labels: map[string]string{
					SyntheticTestLabel: test.Name,
				},
				Annotations: sourceAnnotations(test),
			},
			WorkflowSpec: workflowSpec,
		},
	}, nil
}

func (b *DefaultWorkflowBuilder) BuildWorkflow(
	_ context.Context, test *downlinkv1alpha1.SyntheticTest,
) (*wfv1.Workflow, error) {
	if err := requireRunnableSource(test); err != nil {
		return nil, err
	}

	workflowSpec := b.buildWorkflowSpec(test)

	return &wfv1.Workflow{
		ObjectMeta: metav1.ObjectMeta{
			Name:      test.Name,
			Namespace: test.Namespace,
			Labels: map[string]string{
				SyntheticTestLabel: test.Name,
			},
			Annotations: sourceAnnotations(test),
		},
		Spec: workflowSpec,
	}, nil
}

func (b *DefaultWorkflowBuilder) buildWorkflowSpec(test *downlinkv1alpha1.SyntheticTest) wfv1.WorkflowSpec {
	container := test.Spec.Container
	if container.Image == "" && b.RunnerImage != "" {
		container.Image = b.RunnerImage
	}
	if b.PushgatewayURL != "" {
		hasPushgatewayURL := false
		for _, env := range container.Env {
			if env.Name == PushgatewayURLEnv {
				hasPushgatewayURL = true
				break
			}
		}
		if !hasPushgatewayURL {
			container.Env = append([]corev1.EnvVar{{Name: PushgatewayURLEnv, Value: b.PushgatewayURL}}, container.Env...)
		}
	}
	if len(container.Command) == 0 {
		container.Command = DefaultCommand
	}
	if container.Name == "" {
		container.Name = DefaultName
	}

	template := wfv1.Template{
		Name:      TestRunTemplate,
		Container: &container,
	}

	artifactStorageEnabled := test.Spec.ArtifactStorage != nil && test.Spec.ArtifactStorage.Enabled
	if artifactStorageEnabled {
		template.Outputs = wfv1.Outputs{
			Artifacts: wfv1.Artifacts{
				{
					Name: "playwright-report",
					Path: "/app/playwright-report",
				},
			},
		}
	}

	workflowSpec := wfv1.WorkflowSpec{
		ServiceAccountName: serviceAccountName(test),
		Entrypoint:         test.Spec.Entrypoint,
	}

	if test.Spec.Source.Type() == downlinkv1alpha1.SourceTypeGit {
		template.Inputs.Artifacts = wfv1.Artifacts{{
			Name:             TestsArtifactName,
			Path:             testsMountPath,
			ArtifactLocation: wfv1.ArtifactLocation{HTTP: &wfv1.HTTPArtifact{URL: test.Status.Source.URL}},
		}}
	} else {
		container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{
			Name:      test.Name + "-source",
			MountPath: testsMountPath,
		})
		workflowSpec.Volumes = []corev1.Volume{
			{
				Name: test.Name + "-source",
				VolumeSource: corev1.VolumeSource{
					ConfigMap: &corev1.ConfigMapVolumeSource{
						LocalObjectReference: corev1.LocalObjectReference{
							Name: InlineSourceConfigMapName(test.Name, test.Spec.Source.Inline),
						},
					},
				},
			},
		}
	}
	workflowSpec.Templates = []wfv1.Template{template}

	if artifactStorageEnabled {
		workflowSpec.ArtifactRepositoryRef = &wfv1.ArtifactRepositoryRef{
			ConfigMap: test.Name + "-artifact-repository",
			Key:       "default",
		}
	}

	return workflowSpec
}
