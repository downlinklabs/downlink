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

package v1alpha1

import (
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +kubebuilder:validation:XValidation:rule="[has(self.inline), has(self.git), has(self.bucket), has(self.oci)].exists_one(x, x)",message="exactly one of inline, git, bucket, oci must be set"
type SyntheticTestSource struct {
	// Inline is Playwright test code embedded directly in the SyntheticTest.
	// +kubebuilder:validation:MinLength=1
	Inline string `json:"inline,omitempty"`

	// Git fetches tests from a git repository.
	Git *GitSource `json:"git,omitempty"`

	// Bucket fetches tests from an object storage bucket.
	Bucket *BucketSource `json:"bucket,omitempty"`

	// OCI fetches tests from an OCI artifact in a container registry.
	OCI *OCISource `json:"oci,omitempty"`
}

type GitSource struct {
	// URL is the repository URL, in https or SSH form.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	URL string `json:"url"`

	// Ref is the branch, tag, or commit SHA to check out.
	// +kubebuilder:default=main
	Ref string `json:"ref,omitempty"`

	// Path is the file or directory within the repository holding the tests. Empty means the repository root.
	// +kubebuilder:validation:Optional
	Path string `json:"path,omitempty"`

	// SecretRef names a Secret in the same namespace holding credentials for a private repository.
	// +kubebuilder:validation:XValidation:rule="self.name != ''",message="secretRef must name a Secret"
	SecretRef *v1.LocalObjectReference `json:"secretRef,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="!(has(self.serviceAccountName) && has(self.secretRef))",message="set at most one of serviceAccountName, secretRef"
type BucketSource struct {
	// Provider is the object storage provider: s3, gcs, or azure.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=s3;gcs;azure
	Provider string `json:"provider"`

	// URL identifies the bucket and prefix holding the tests.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	URL string `json:"url"`

	// ServiceAccountName is the ServiceAccount whose workload identity reads the bucket.
	ServiceAccountName string `json:"serviceAccountName,omitempty"`

	// SecretRef names a Secret in the same namespace holding bucket credentials, used when workload identity is unavailable.
	// +kubebuilder:validation:XValidation:rule="self.name != ''",message="secretRef must name a Secret"
	SecretRef *v1.LocalObjectReference `json:"secretRef,omitempty"`
}

type OCISource struct {
	// Ref is the OCI artifact reference. Pin by tag or digest so runs are reproducible.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Ref string `json:"ref"`

	// PullSecrets name Secrets in the same namespace used to pull from a private registry.
	// +listType=atomic
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:XValidation:rule="self.all(s, s.name != '')",message="each pull secret must name a Secret"
	PullSecrets []v1.LocalObjectReference `json:"pullSecrets,omitempty"`
}

type ArtifactStorageSpec struct {
	// Enabled is the feature gate. When false all other fields are ignored.
	Enabled bool `json:"enabled"`

	// Bucket is the object storage bucket name. Required when Enabled is true.
	// +kubebuilder:validation:Optional
	Bucket string `json:"bucket,omitempty"`

	// Endpoint is the S3-compatible API endpoint URL.
	// Leave empty to use the AWS S3 default endpoint.
	// Set for MinIO (e.g. "http://minio.minio-ns.svc:9000") or GCS S3 interop
	// (e.g. "https://storage.googleapis.com").
	// +kubebuilder:validation:Optional
	Endpoint string `json:"endpoint,omitempty"`

	// Region is the storage region (e.g. "us-east-2"). Optional for MinIO.
	// +kubebuilder:validation:Optional
	Region string `json:"region,omitempty"`

	// CredentialsSecret names a Secret in the same namespace containing keys
	// "accessKey" and "secretKey" for static credential authentication.
	// The operator does not create this Secret; it must already exist.
	// +kubebuilder:validation:Optional
	CredentialsSecret string `json:"credentialsSecret,omitempty"`

	// UseSDKCreds instructs the artifact store to use the AWS SDK default
	// credential chain (environment variables, EC2 instance profile, ECS task
	// role, etc.) instead of explicit credentials. Set this to true when running
	// on EC2 with an instance profile or in any environment where ambient
	// credentials are available. CredentialsSecret is ignored when true.
	// +kubebuilder:validation:Optional
	UseSDKCreds bool `json:"useSDKCreds,omitempty"`

	// ServiceAccountAnnotations are merged onto the workflow ServiceAccount.
	// Use {"eks.amazonaws.com/role-arn": "<arn>"} for AWS IRSA (EKS only).
	// Use {"iam.gke.io/gcp-service-account": "<email>"} for GKE Workload Identity.
	// When non-empty, also implies UseSDKCreds. CredentialsSecret is ignored.
	// +kubebuilder:validation:Optional
	ServiceAccountAnnotations map[string]string `json:"serviceAccountAnnotations,omitempty"`
}

type SyntheticTestSpec struct {
	Schedule string `json:"schedule,omitempty"`
	// +kubebuilder:validation:Required
	Source             SyntheticTestSource  `json:"source"`
	ServiceAccountName *string              `json:"serviceAccountName,omitempty"`
	Entrypoint         string               `json:"entrypoint,omitempty"`
	Container          v1.Container         `json:"container,omitempty"`
	ArtifactStorage    *ArtifactStorageSpec `json:"artifactStorage,omitempty"`
}

// SyntheticTestStatus defines the observed state of SyntheticTest.
type SyntheticTestStatus struct {
	// LastRunPhase is the phase of the most recent SyntheticTestRun (Succeeded, Failed, or Running).
	// Empty when the test has never run.
	// +kubebuilder:validation:Optional
	LastRunPhase string `json:"lastRunPhase,omitempty"`

	// LastRunAt is the completion timestamp of the most recent SyntheticTestRun.
	// Nil when the test has never completed a run.
	// +kubebuilder:validation:Optional
	LastRunAt *metav1.Time `json:"lastRunAt,omitempty"`

	// Source is the external test source the fetcher has prepared for runs. Absent for inline tests.
	// +kubebuilder:validation:Optional
	Source *SourceStatus `json:"source,omitempty"`

	// Conditions report the observed state of the SyntheticTest, including whether its source type is supported.
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:Optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Schedule",type=string,JSONPath=".spec.schedule"
// +kubebuilder:printcolumn:name="Source",type=string,JSONPath=".status.conditions[?(@.type==\"SourceReady\")].reason"
// +kubebuilder:printcolumn:name="Last Run",type=string,JSONPath=".status.lastRunPhase"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// SyntheticTest is the Schema for the synthetictests API.
type SyntheticTest struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SyntheticTestSpec   `json:"spec,omitempty"`
	Status SyntheticTestStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SyntheticTestList contains a list of SyntheticTest.
type SyntheticTestList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SyntheticTest `json:"items"`
}

func init() {
	SchemeBuilder.Register(&SyntheticTest{}, &SyntheticTestList{})
}
