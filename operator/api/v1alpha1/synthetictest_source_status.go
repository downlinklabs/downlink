package v1alpha1

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	ConditionSourceReady = "SourceReady"
	ReasonPending        = "Pending"
	ReasonReady          = "Ready"
)

// SourceStatus is the external test source currently prepared by the fetcher for a SyntheticTest.
// Only the fetcher writes it.
type SourceStatus struct {
	// ObservedGeneration is the SyntheticTest generation the fetcher last acted on.
	// +kubebuilder:validation:Optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Revision is the immutable revision offered to new runs, such as a full git commit SHA.
	// Empty until the first successful pull.
	// +kubebuilder:validation:Optional
	Revision string `json:"revision,omitempty"`

	// SourceHash identifies the source declaration that produced Revision.
	// +kubebuilder:validation:Optional
	SourceHash string `json:"sourceHash,omitempty"`

	// Digest is the sha256 digest of the prepared archive for Revision.
	// +kubebuilder:validation:Optional
	Digest string `json:"digest,omitempty"`

	// URL is the signed, cluster-internal download URL of the prepared archive for Revision.
	// +kubebuilder:validation:Optional
	URL string `json:"url,omitempty"`

	// History holds the current revision and up to two previous ones, newest first.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MaxItems=3
	// +listType=atomic
	History []SourceRevision `json:"history,omitempty"`

	// LastError describes the most recent failed check or pull. Cleared by the next success.
	// +kubebuilder:validation:Optional
	LastError *SourceError `json:"lastError,omitempty"`
}

// SourceRevision is one prepared revision of an external test source.
type SourceRevision struct {
	// Revision is the immutable revision, such as a full git commit SHA.
	Revision string `json:"revision"`

	// Digest is the sha256 digest of the prepared archive.
	Digest string `json:"digest"`

	// SourceHash identifies the source declaration that produced this revision.
	SourceHash string `json:"sourceHash"`

	// URL is the signed, cluster-internal download URL of the prepared archive.
	URL string `json:"url"`

	// PreparedTime is when the fetcher prepared this revision.
	PreparedTime metav1.Time `json:"preparedTime"`
}

// SourceError is a failed check or pull of an external test source.
type SourceError struct {
	// Reason classifies the failure.
	// +kubebuilder:validation:Enum=Unauthorized;NotFound;Timeout;Unreachable;InvalidBundle;UnsupportedMediaType;Unknown
	Reason FetchFailureReason `json:"reason"`

	// Message describes the failure without credentials.
	// +kubebuilder:validation:MaxLength=1024
	Message string `json:"message"`

	// Time is when the failure happened.
	Time metav1.Time `json:"time"`
}

type externalSource struct {
	Git    *GitSource    `json:"git,omitempty"`
	Bucket *BucketSource `json:"bucket,omitempty"`
	OCI    *OCISource    `json:"oci,omitempty"`
}

// ExternalSourceHash identifies an external source declaration, or returns "" for inline and empty sources.
func ExternalSourceHash(source SyntheticTestSource) string {
	switch source.Type() {
	case SourceTypeInline, "":
		return ""
	}
	encoded, err := json.Marshal(externalSource{Git: source.Git, Bucket: source.Bucket, OCI: source.OCI})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Schedulable reports whether runs may be created for an external-source SyntheticTest: its source type is
// supported and the fetcher has prepared a revision for its current source declaration.
func Schedulable(test *SyntheticTest) bool {
	hash := ExternalSourceHash(test.Spec.Source)
	if hash == "" || test.Status.Source == nil || test.Status.Source.Revision == "" {
		return false
	}
	return test.Status.Source.SourceHash == hash &&
		meta.IsStatusConditionTrue(test.Status.Conditions, ConditionSourceSupported)
}
