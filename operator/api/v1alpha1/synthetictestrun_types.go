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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type SyntheticTestRunSpec struct {
	Name         string       `json:"name"`
	WorkflowName string       `json:"workflowName"`
	StartedAt    *metav1.Time `json:"startedAt,omitempty"`
}

// RunSource records where the test content of a single run came from.
type RunSource struct {
	// Type is the source type this run executed.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=inline;git;bucket;oci
	Type SourceType `json:"type"`

	// Revision is the immutable revision of the test content this run executed.
	// Empty when the run ended before content was placed.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MaxLength=512
	Revision string `json:"revision,omitempty"`
}

const PhaseSourceFetchFailed = "SourceFetchFailed"

// FetchFailureReason classifies why a run's test source could not be fetched.
type FetchFailureReason string

const (
	FetchFailureUnauthorized         FetchFailureReason = "Unauthorized"
	FetchFailureNotFound             FetchFailureReason = "NotFound"
	FetchFailureTimeout              FetchFailureReason = "Timeout"
	FetchFailureUnreachable          FetchFailureReason = "Unreachable"
	FetchFailureInvalidBundle        FetchFailureReason = "InvalidBundle"
	FetchFailureUnsupportedMediaType FetchFailureReason = "UnsupportedMediaType"
	FetchFailureUnknown              FetchFailureReason = "Unknown"
)

func (r FetchFailureReason) IsKnown() bool {
	switch r {
	case FetchFailureUnauthorized, FetchFailureNotFound, FetchFailureTimeout, FetchFailureUnreachable,
		FetchFailureInvalidBundle, FetchFailureUnsupportedMediaType, FetchFailureUnknown:
		return true
	}
	return false
}

// FetchFailure records why a run's test source could not be fetched.
type FetchFailure struct {
	// Reason is why the run's test source could not be fetched.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=Unauthorized;NotFound;Timeout;Unreachable;InvalidBundle;UnsupportedMediaType;Unknown
	Reason FetchFailureReason `json:"reason"`

	// Message is a short, secret-free description of the fetch failure.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MaxLength=1024
	Message string `json:"message,omitempty"`
}

type SyntheticTestRunStatus struct {
	Phase       string       `json:"phase"` // Succeeded, Failed, Error, Running, SourceFetchFailed
	FinishedAt  *metav1.Time `json:"finishedAt,omitempty"`
	Message     string       `json:"message,omitempty"`
	ArtifactURL string       `json:"artifactURL,omitempty"`

	// Source is the source of the test content this run executed.
	// Absent on runs created before source tracking.
	// +kubebuilder:validation:Optional
	Source *RunSource `json:"source,omitempty"`

	// FetchFailure explains why the test source could not be fetched.
	// Present only when phase is SourceFetchFailed.
	// +kubebuilder:validation:Optional
	FetchFailure *FetchFailure `json:"fetchFailure,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status

// SyntheticTestRun is the Schema for the synthetictestruns API.
type SyntheticTestRun struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SyntheticTestRunSpec   `json:"spec,omitempty"`
	Status SyntheticTestRunStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SyntheticTestRunList contains a list of SyntheticTestRun.
type SyntheticTestRunList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SyntheticTestRun `json:"items"`
}

func init() {
	SchemeBuilder.Register(&SyntheticTestRun{}, &SyntheticTestRunList{})
}
