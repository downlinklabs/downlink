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
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	sigsyaml "sigs.k8s.io/yaml"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	"k8s.io/utils/ptr"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/pkg/builder"
)

// SyntheticTestReconciler reconciles a SyntheticTest object
type SyntheticTestReconciler struct {
	client.Client
	Scheme          *runtime.Scheme
	WorkflowBuilder builder.WorkflowBuilder
	FetcherEnabled  bool
}

// +kubebuilder:rbac:groups=downlinklabs.io,resources=synthetictests,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=downlinklabs.io,resources=synthetictests/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=downlinklabs.io,resources=synthetictests/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=serviceaccounts,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=roles,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=rolebindings,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=argoproj.io,resources=cronworkflows,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=argoproj.io,resources=workflowtaskresults,verbs=create;patch

func (r *SyntheticTestReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	syntheticTest := &downlinkv1alpha1.SyntheticTest{}
	if err := r.Get(ctx, req.NamespacedName, syntheticTest); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	supported, err := r.reconcileSourceSupport(ctx, syntheticTest)
	if err != nil || !supported {
		return ctrl.Result{}, err
	}

	external := syntheticTest.Spec.Source.Type() != downlinkv1alpha1.SourceTypeInline
	if err := r.reconcileSourceReady(ctx, syntheticTest, external); err != nil {
		return ctrl.Result{}, err
	}
	if !external {
		if err := r.ensureInlineSourceConfigMap(ctx, syntheticTest); err != nil {
			return ctrl.Result{}, err
		}
	}

	if err := r.reconcileRunIdentity(ctx, syntheticTest); err != nil {
		return ctrl.Result{}, err
	}

	if external && !downlinkv1alpha1.Schedulable(syntheticTest) {
		if err := r.deleteCronWorkflow(ctx, syntheticTest); err != nil {
			return ctrl.Result{}, err
		}
		if err := r.pruneInlineSourceConfigMaps(ctx, syntheticTest); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, r.reconcileArtifactRepository(ctx, syntheticTest)
	}

	workflow, err := r.WorkflowBuilder.BuildCronWorkflow(ctx, syntheticTest)
	if err != nil {
		return ctrl.Result{}, err
	}

	if err := ctrl.SetControllerReference(syntheticTest, workflow, r.Scheme); err != nil {
		return ctrl.Result{}, err
	}

	existing := &wfv1.CronWorkflow{}
	existing.Name = workflow.Name
	existing.Namespace = workflow.Namespace
	_, err = controllerutil.CreateOrUpdate(ctx, r.Client, existing, func() error {
		existing.Labels = workflow.Labels
		existing.Spec = workflow.Spec
		return ctrl.SetControllerReference(syntheticTest, existing, r.Scheme)
	})
	if err != nil {
		return ctrl.Result{}, err
	}

	if err := r.pruneInlineSourceConfigMaps(ctx, syntheticTest); err != nil {
		return ctrl.Result{}, err
	}

	if err := r.reconcileArtifactRepository(ctx, syntheticTest); err != nil {
		return ctrl.Result{}, err
	}

	_ = log
	return ctrl.Result{}, nil
}

func (r *SyntheticTestReconciler) reconcileRunIdentity(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) error {
	saName := test.Name
	if test.Spec.ServiceAccountName != nil && *test.Spec.ServiceAccountName != "" {
		saName = *test.Spec.ServiceAccountName
	}
	serviceAccount := &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      saName,
			Namespace: test.Namespace,
		},
	}
	if err := ctrl.SetControllerReference(test, serviceAccount, r.Scheme); err != nil {
		return err
	}
	if _, err := controllerutil.CreateOrUpdate(ctx, r.Client, serviceAccount, func() error {
		if test.Spec.ArtifactStorage != nil &&
			test.Spec.ArtifactStorage.Enabled &&
			len(test.Spec.ArtifactStorage.ServiceAccountAnnotations) > 0 {
			if serviceAccount.Annotations == nil {
				serviceAccount.Annotations = make(map[string]string)
			}
			for k, v := range test.Spec.ArtifactStorage.ServiceAccountAnnotations {
				serviceAccount.Annotations[k] = v
			}
		}
		return ctrl.SetControllerReference(test, serviceAccount, r.Scheme)
	}); err != nil {
		return err
	}

	role := &rbacv1.Role{
		ObjectMeta: metav1.ObjectMeta{
			Name:      test.Name,
			Namespace: test.Namespace,
		},
		Rules: []rbacv1.PolicyRule{
			{
				APIGroups: []string{"argoproj.io"},
				Resources: []string{"workflowtaskresults"},
				Verbs:     []string{"create", "patch"},
			},
		},
	}

	if err := ctrl.SetControllerReference(test, role, r.Scheme); err != nil {
		return err
	}
	if err := r.Create(ctx, role); err != nil && !errors.IsAlreadyExists(err) {
		return err
	}

	rb := &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      test.Name,
			Namespace: test.Namespace,
		},
		RoleRef: rbacv1.RoleRef{
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "Role",
			Name:     test.Name,
		},
		Subjects: []rbacv1.Subject{
			{
				Kind:      "ServiceAccount",
				Name:      saName,
				Namespace: test.Namespace,
			},
		},
	}

	if err := ctrl.SetControllerReference(test, rb, r.Scheme); err != nil {
		return err
	}
	if err := r.Create(ctx, rb); err != nil && !errors.IsAlreadyExists(err) {
		return err
	}
	return nil
}

const (
	inlineSourceDataKey           = "test.spec.ts"
	retainedPreviousInlineSources = 2
)

func (r *SyntheticTestReconciler) ensureInlineSourceConfigMap(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) error {
	configMap := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      builder.InlineSourceConfigMapName(test.Name, test.Spec.Source.Inline),
			Namespace: test.Namespace,
			Labels:    map[string]string{builder.SyntheticTestLabel: test.Name},
			Annotations: map[string]string{
				builder.SourceGenerationAnnotation: strconv.FormatInt(test.Generation, 10),
			},
		},
		Immutable: ptr.To(true),
		Data:      map[string]string{inlineSourceDataKey: test.Spec.Source.Inline},
	}
	if err := ctrl.SetControllerReference(test, configMap, r.Scheme); err != nil {
		return err
	}
	if err := r.Create(ctx, configMap); err != nil && !errors.IsAlreadyExists(err) {
		return err
	}
	return nil
}

func (r *SyntheticTestReconciler) pruneInlineSourceConfigMaps(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) error {
	list := &corev1.ConfigMapList{}
	if err := r.List(ctx, list, client.InNamespace(test.Namespace),
		client.MatchingLabels{builder.SyntheticTestLabel: test.Name}); err != nil {
		return err
	}

	current := builder.InlineSourceConfigMapName(test.Name, test.Spec.Source.Inline)
	previous := make([]corev1.ConfigMap, 0, len(list.Items))
	for _, configMap := range list.Items {
		if configMap.Name != current && metav1.IsControlledBy(&configMap, test) {
			previous = append(previous, configMap)
		}
	}
	slices.SortFunc(previous, func(a, b corev1.ConfigMap) int {
		return cmp.Compare(sourceGeneration(b), sourceGeneration(a))
	})

	for i := retainedPreviousInlineSources; i < len(previous); i++ {
		if err := r.Delete(ctx, &previous[i]); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return r.deleteLegacyInlineConfigMap(ctx, test)
}

func (r *SyntheticTestReconciler) deleteLegacyInlineConfigMap(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) error {
	legacy := &corev1.ConfigMap{}
	err := r.Get(ctx, client.ObjectKey{Namespace: test.Namespace, Name: test.Name + "-config"}, legacy)
	if errors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !metav1.IsControlledBy(legacy, test) {
		return nil
	}
	return client.IgnoreNotFound(r.Delete(ctx, legacy))
}

func sourceGeneration(configMap corev1.ConfigMap) int64 {
	generation, err := strconv.ParseInt(configMap.Annotations[builder.SourceGenerationAnnotation], 10, 64)
	if err != nil {
		return -1
	}
	return generation
}

func (r *SyntheticTestReconciler) sourceSupport(sourceType downlinkv1alpha1.SourceType) (bool, string) {
	switch {
	case sourceType == downlinkv1alpha1.SourceTypeInline:
		return true, ""
	case sourceType == downlinkv1alpha1.SourceTypeGit && r.FetcherEnabled:
		return true, ""
	case sourceType == downlinkv1alpha1.SourceTypeGit:
		return false, fmt.Sprintf("source type %q is not supported by this installation: fetcher is not enabled", sourceType)
	default:
		return false, fmt.Sprintf("source type %q is not supported by this operator version", sourceType)
	}
}

func (r *SyntheticTestReconciler) reconcileSourceSupport(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) (bool, error) {
	sourceType := test.Spec.Source.Type()
	supported, unsupportedMessage := r.sourceSupport(sourceType)

	condition := metav1.Condition{
		Type:               downlinkv1alpha1.ConditionSourceSupported,
		ObservedGeneration: test.Generation,
		Status:             metav1.ConditionTrue,
		Reason:             downlinkv1alpha1.ReasonSupported,
		Message:            fmt.Sprintf("source type %q is supported", sourceType),
	}
	if !supported {
		condition.Status = metav1.ConditionFalse
		condition.Reason = downlinkv1alpha1.ReasonUnsupportedSourceType
		condition.Message = unsupportedMessage
	}

	patch := client.MergeFrom(test.DeepCopy())
	if meta.SetStatusCondition(&test.Status.Conditions, condition) {
		if err := r.Status().Patch(ctx, test, patch); err != nil {
			return false, err
		}
	}

	if !supported {
		if meta.FindStatusCondition(test.Status.Conditions, downlinkv1alpha1.ConditionSourceReady) != nil {
			patch := client.MergeFrom(test.DeepCopy())
			meta.RemoveStatusCondition(&test.Status.Conditions, downlinkv1alpha1.ConditionSourceReady)
			if err := r.Status().Patch(ctx, test, patch); err != nil {
				return false, err
			}
		}
		if err := r.deleteCronWorkflow(ctx, test); err != nil {
			return false, err
		}
	}

	return supported, nil
}

func (r *SyntheticTestReconciler) deleteCronWorkflow(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) error {
	staleSchedule := &wfv1.CronWorkflow{ObjectMeta: metav1.ObjectMeta{Name: test.Name, Namespace: test.Namespace}}
	return client.IgnoreNotFound(r.Delete(ctx, staleSchedule))
}

func (r *SyntheticTestReconciler) reconcileSourceReady(ctx context.Context, test *downlinkv1alpha1.SyntheticTest,
	external bool) error {
	patch := client.MergeFrom(test.DeepCopy())
	changed := false
	if external {
		changed = meta.SetStatusCondition(&test.Status.Conditions, sourceReadyCondition(test))
	} else {
		changed = meta.RemoveStatusCondition(&test.Status.Conditions, downlinkv1alpha1.ConditionSourceReady)
	}
	if !changed {
		return nil
	}
	return r.Status().Patch(ctx, test, patch)
}

// artifactRepoS3 is the schema for the s3 section of an Argo artifact repository ConfigMap entry.
type artifactRepoS3 struct {
	Bucket          string        `json:"bucket"`
	Endpoint        string        `json:"endpoint,omitempty"`
	Region          string        `json:"region,omitempty"`
	UseSDKCreds     bool          `json:"useSDKCreds,omitempty"`
	AccessKeySecret *secretKeyRef `json:"accessKeySecret,omitempty"`
	SecretKeySecret *secretKeyRef `json:"secretKeySecret,omitempty"`
	KeyFormat       string        `json:"keyFormat"`
}

type secretKeyRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

type artifactRepoConfig struct {
	S3 artifactRepoS3 `json:"s3"`
}

func (r *SyntheticTestReconciler) reconcileArtifactRepository(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) error {
	log := logf.FromContext(ctx)
	storage := test.Spec.ArtifactStorage
	if storage == nil || !storage.Enabled {
		return nil
	}
	if storage.Bucket == "" {
		log.Info("artifactStorage.bucket is required when enabled; skipping artifact repository reconciliation", "test", test.Name)
		return nil
	}

	yamlContent, err := buildArtifactRepositoryYAML(storage)
	if err != nil {
		return err
	}

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      test.Name + "-artifact-repository",
			Namespace: test.Namespace,
		},
	}
	if err := ctrl.SetControllerReference(test, cm, r.Scheme); err != nil {
		return err
	}
	_, err = controllerutil.CreateOrUpdate(ctx, r.Client, cm, func() error {
		cm.Data = map[string]string{
			"default": yamlContent,
		}
		return ctrl.SetControllerReference(test, cm, r.Scheme)
	})
	return err
}

func buildArtifactRepositoryYAML(storage *downlinkv1alpha1.ArtifactStorageSpec) (string, error) {
	const keyFormat = `{{workflow.name}}/playwright-report`

	s3 := artifactRepoS3{
		Bucket:    storage.Bucket,
		Endpoint:  storage.Endpoint,
		Region:    storage.Region,
		KeyFormat: keyFormat,
	}

	// UseSDKCreds covers EC2 instance profile, EKS IRSA (via SA annotation), and
	// any other ambient AWS credential source. ServiceAccountAnnotations also imply it.
	if storage.UseSDKCreds || len(storage.ServiceAccountAnnotations) > 0 {
		s3.UseSDKCreds = true
	} else if storage.CredentialsSecret != "" {
		s3.AccessKeySecret = &secretKeyRef{Name: storage.CredentialsSecret, Key: "accessKey"}
		s3.SecretKeySecret = &secretKeyRef{Name: storage.CredentialsSecret, Key: "secretKey"}
	}

	bytes, err := sigsyaml.Marshal(artifactRepoConfig{S3: s3})
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

func (r *SyntheticTestReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&downlinkv1alpha1.SyntheticTest{}).
		Named("synthetictest").
		Complete(r)
}
