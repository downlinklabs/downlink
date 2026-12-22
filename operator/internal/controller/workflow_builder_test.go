package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

var _ = Describe("DefaultWorkflowBuilder", func() {
	var (
		builder *DefaultWorkflowBuilder
		sa      string
		test    *downlinkv1alpha1.SyntheticTest
	)

	BeforeEach(func() {
		builder = &DefaultWorkflowBuilder{RunnerImage: "test-runner:latest", PushgatewayURL: testPushgatewayURL}
		sa = "test-sa"
		test = &downlinkv1alpha1.SyntheticTest{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-synthetic",
				Namespace: testNamespace,
				UID:       types.UID("uid-abc"),
			},
			Spec: downlinkv1alpha1.SyntheticTestSpec{
				Schedule:           "*/10 * * * *",
				ServiceAccountName: &sa,
				Entrypoint:         testEntrypoint,
				Source: downlinkv1alpha1.SyntheticTestSource{
					Inline: "import { test } from '@playwright/test'",
				},
			},
		}
	})

	Describe("BuildCronWorkflow and BuildWorkflow share identical container and volume config", func() {
		It("produces the same container image, command, name, and volume mounts for both product types", func() {
			cw, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())

			wf, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())

			cwSpec := cw.Spec.WorkflowSpec
			wfSpec := wf.Spec

			Expect(cwSpec.ServiceAccountName).To(Equal(wfSpec.ServiceAccountName))
			Expect(cwSpec.Entrypoint).To(Equal(wfSpec.Entrypoint))
			Expect(cwSpec.Templates).To(HaveLen(len(wfSpec.Templates)))

			cwContainer := cwSpec.Templates[0].Container
			wfContainer := wfSpec.Templates[0].Container
			Expect(cwContainer.Image).To(Equal(wfContainer.Image))
			Expect(cwContainer.Command).To(Equal(wfContainer.Command))
			Expect(cwContainer.Name).To(Equal(wfContainer.Name))
			Expect(cwContainer.VolumeMounts).To(Equal(wfContainer.VolumeMounts))

			Expect(cwSpec.Volumes).To(Equal(wfSpec.Volumes))
		})

		It("mounts the content-addressed inline source ConfigMap in both", func() {
			expected := builderpkg.InlineSourceConfigMapName(test.Name, test.Spec.Source.Inline)

			cw, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			wf, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())

			Expect(cw.Spec.WorkflowSpec.Volumes[0].ConfigMap.Name).To(Equal(expected))
			Expect(wf.Spec.Volumes[0].ConfigMap.Name).To(Equal(expected))
		})

		It("keeps a workflow built before an edit pointing at the pre-edit content and revision", func() {
			before, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())

			edited := test.DeepCopy()
			edited.Spec.Source.Inline = test.Spec.Source.Inline + "\n// edited"
			after, err := builder.BuildWorkflow(context.Background(), edited)
			Expect(err).NotTo(HaveOccurred())

			Expect(before.Spec.Volumes[0].ConfigMap.Name).To(Equal(builderpkg.InlineSourceConfigMapName(test.Name, test.Spec.Source.Inline)))
			Expect(before.Annotations[builderpkg.SourceRevisionAnnotation]).To(Equal(builderpkg.InlineRevision(test.Spec.Source.Inline)))
			Expect(after.Spec.Volumes[0].ConfigMap.Name).NotTo(Equal(before.Spec.Volumes[0].ConfigMap.Name))
			Expect(after.Annotations[builderpkg.SourceRevisionAnnotation]).NotTo(Equal(before.Annotations[builderpkg.SourceRevisionAnnotation]))
		})
	})

	Describe("source annotations", func() {
		It("declares the inline source type and revision on every workflow the CronWorkflow spawns", func() {
			cw, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			Expect(cw.Spec.WorkflowMetadata.Annotations).To(Equal(map[string]string{
				builderpkg.SourceTypeAnnotation:     string(downlinkv1alpha1.SourceTypeInline),
				builderpkg.SourceRevisionAnnotation: builderpkg.InlineRevision(test.Spec.Source.Inline),
			}))
			Expect(cw.Spec.WorkflowMetadata.Labels).To(Equal(map[string]string{builderpkg.SyntheticTestLabel: test.Name}))
		})

		It("declares the inline source type and revision on an on-demand workflow", func() {
			wf, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			Expect(wf.Annotations).To(Equal(map[string]string{
				builderpkg.SourceTypeAnnotation:     string(downlinkv1alpha1.SourceTypeInline),
				builderpkg.SourceRevisionAnnotation: builderpkg.InlineRevision(test.Spec.Source.Inline),
			}))
			Expect(wf.Labels).To(Equal(map[string]string{builderpkg.SyntheticTestLabel: test.Name}))
		})

		It("declares different revisions for different inline content", func() {
			first, err := builder.BuildWorkflow(context.Background(), newSyntheticTest("rev-a", downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline}))
			Expect(err).NotTo(HaveOccurred())
			second, err := builder.BuildWorkflow(context.Background(), newSyntheticTest("rev-b", downlinkv1alpha1.SyntheticTestSource{Inline: sampleInline + "\n"}))
			Expect(err).NotTo(HaveOccurred())
			Expect(first.Annotations[builderpkg.SourceRevisionAnnotation]).NotTo(Equal(second.Annotations[builderpkg.SourceRevisionAnnotation]))
		})
	})

	Describe("BuildWorkflow", func() {
		It("returns a *wfv1.Workflow (not a CronWorkflow) and the CronWorkflow variant carries the schedule", func() {
			wf, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			Expect(wf).NotTo(BeNil())

			// The WorkflowSpec itself has no schedule field; only CronWorkflowSpec does.
			// Confirm the CronWorkflow carries the schedule while the Workflow's spec does not.
			cw, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			Expect(cw.Spec.Schedules).NotTo(BeEmpty())
			// wf.Spec is wfv1.WorkflowSpec — the absence of Schedules is structural.
			Expect(wf.Spec.Entrypoint).To(Equal(test.Spec.Entrypoint))
		})

		It("applies container defaults when fields are empty", func() {
			wf, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			c := wf.Spec.Templates[0].Container
			Expect(c.Image).To(Equal("test-runner:latest"))
			Expect(c.Command).To(Equal(defaultCommand))
			Expect(c.Name).To(Equal(defaultName))
		})

		It("injects PUSHGATEWAY_URL env var when PushgatewayURL is set", func() {
			wf, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			c := wf.Spec.Templates[0].Container
			Expect(c.Env).To(ContainElement(
				corev1.EnvVar{Name: builderpkg.PushgatewayURLEnv, Value: testPushgatewayURL},
			))
		})

		It("does not overwrite a CR-level PUSHGATEWAY_URL with the builder default", func() {
			test.Spec.Container.Env = []corev1.EnvVar{
				{Name: builderpkg.PushgatewayURLEnv, Value: "http://cr-override:9091"},
			}
			wf, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			count := 0
			for _, env := range wf.Spec.Templates[0].Container.Env {
				if env.Name == builderpkg.PushgatewayURLEnv {
					count++
				}
			}
			Expect(count).To(Equal(1))
			Expect(wf.Spec.Templates[0].Container.Env[0]).To(Equal(
				corev1.EnvVar{Name: builderpkg.PushgatewayURLEnv, Value: "http://cr-override:9091"},
			))
		})

		It("uses CR container image over RunnerImage when both are set", func() {
			test.Spec.Container.Image = "cr-override:latest"
			wf, err := builder.BuildWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			Expect(wf.Spec.Templates[0].Container.Image).To(Equal("cr-override:latest"))
		})
	})

	Describe("BuildCronWorkflow", func() {
		It("sets the schedule from the SyntheticTest spec", func() {
			cw, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			Expect(cw.Spec.Schedules).To(ConsistOf("*/10 * * * *"))
		})

		It("returns an error when schedule is empty", func() {
			test.Spec.Schedule = ""
			_, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).To(HaveOccurred())
		})

		It("returns an error when source inline is empty", func() {
			test.Spec.Source.Inline = ""
			_, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).To(HaveOccurred())
		})

		It("returns ErrUnsupportedSource for a source type it cannot run", func() {
			test.Spec.Source = downlinkv1alpha1.SyntheticTestSource{OCI: &downlinkv1alpha1.OCISource{Ref: testOCIRef}}
			_, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).To(MatchError(builderpkg.ErrUnsupportedSource))
			Expect(err.Error()).To(ContainSubstring(`"oci"`))

			_, err = builder.BuildWorkflow(context.Background(), test)
			Expect(err).To(MatchError(builderpkg.ErrUnsupportedSource))
		})

		It("defaults service account name to the SyntheticTest name when nil", func() {
			test.Spec.ServiceAccountName = nil
			cw, err := builder.BuildCronWorkflow(context.Background(), test)
			Expect(err).NotTo(HaveOccurred())
			Expect(cw.Spec.WorkflowSpec.ServiceAccountName).To(Equal(test.Name))
		})

		Context("artifact storage", func() {
			It("sets ArtifactRepositoryRef when artifact storage is enabled", func() {
				test.Spec.ArtifactStorage = &downlinkv1alpha1.ArtifactStorageSpec{
					Enabled: true,
					Bucket:  "my-bucket",
				}
				cw, err := builder.BuildCronWorkflow(context.Background(), test)
				Expect(err).NotTo(HaveOccurred())
				ref := cw.Spec.WorkflowSpec.ArtifactRepositoryRef
				Expect(ref).NotTo(BeNil())
				Expect(ref.ConfigMap).To(Equal(test.Name + "-artifact-repository"))
				Expect(ref.Key).To(Equal("default"))
			})

			It("declares the playwright-report output artifact when enabled", func() {
				test.Spec.ArtifactStorage = &downlinkv1alpha1.ArtifactStorageSpec{
					Enabled: true,
					Bucket:  "my-bucket",
				}
				cw, err := builder.BuildCronWorkflow(context.Background(), test)
				Expect(err).NotTo(HaveOccurred())
				tmpl := cw.Spec.WorkflowSpec.Templates[0]
				Expect(tmpl.Outputs.Artifacts).To(HaveLen(1))
				Expect(tmpl.Outputs.Artifacts[0].Name).To(Equal("playwright-report"))
				Expect(tmpl.Outputs.Artifacts[0].Path).To(Equal("/app/playwright-report"))
			})

			It("leaves ArtifactRepositoryRef nil when artifact storage is disabled", func() {
				cw, err := builder.BuildCronWorkflow(context.Background(), test)
				Expect(err).NotTo(HaveOccurred())
				Expect(cw.Spec.WorkflowSpec.ArtifactRepositoryRef).To(BeNil())
			})

			It("leaves ArtifactRepositoryRef nil when ArtifactStorage spec is nil", func() {
				test.Spec.ArtifactStorage = nil
				cw, err := builder.BuildCronWorkflow(context.Background(), test)
				Expect(err).NotTo(HaveOccurred())
				Expect(cw.Spec.WorkflowSpec.ArtifactRepositoryRef).To(BeNil())
			})
		})
	})
})
