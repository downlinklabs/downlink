package httpapi

import (
	"testing"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

func TestProjectRun_SourceFields(t *testing.T) {
	const fullRevision = "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	cases := []struct {
		name         string
		source       *downlinkv1alpha1.RunSource
		wantType     *string
		wantRevision *string
	}{
		{name: "run predates source tracking", source: nil},
		{
			name:         "inline with revision",
			source:       &downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeInline, Revision: fullRevision},
			wantType:     stringPtr("inline"),
			wantRevision: stringPtr(fullRevision),
		},
		{
			name:     "git without revision",
			source:   &downlinkv1alpha1.RunSource{Type: downlinkv1alpha1.SourceTypeGit},
			wantType: stringPtr("git"),
		},
	}
	store := &k8sStore{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := &downlinkv1alpha1.SyntheticTestRun{Status: downlinkv1alpha1.SyntheticTestRunStatus{Source: tc.source}}
			view := store.projectRun("c", run)
			assertStringPtr(t, "SourceType", view.SourceType, tc.wantType)
			assertStringPtr(t, "SourceRevision", view.SourceRevision, tc.wantRevision)
		})
	}
}

func stringPtr(s string) *string { return &s }

func assertStringPtr(t *testing.T, field string, got, want *string) {
	t.Helper()
	switch {
	case got == nil && want == nil:
	case got == nil:
		t.Errorf("%s = nil, want %q", field, *want)
	case want == nil:
		t.Errorf("%s = %q, want nil", field, *got)
	case *got != *want:
		t.Errorf("%s = %q, want %q", field, *got, *want)
	}
}

func TestProjectRun_FetchFailureFields(t *testing.T) {
	cases := []struct {
		name        string
		status      downlinkv1alpha1.SyntheticTestRunStatus
		wantReason  *string
		wantMessage *string
	}{
		{name: "run predates fetch classification", status: downlinkv1alpha1.SyntheticTestRunStatus{Phase: "Failed"}},
		{
			name: "fetch failure with message",
			status: downlinkv1alpha1.SyntheticTestRunStatus{
				Phase:        downlinkv1alpha1.PhaseSourceFetchFailed,
				FetchFailure: &downlinkv1alpha1.FetchFailure{Reason: downlinkv1alpha1.FetchFailureNotFound, Message: "m"},
			},
			wantReason:  stringPtr("NotFound"),
			wantMessage: stringPtr("m"),
		},
		{
			name: "fetch failure without message",
			status: downlinkv1alpha1.SyntheticTestRunStatus{
				Phase:        downlinkv1alpha1.PhaseSourceFetchFailed,
				FetchFailure: &downlinkv1alpha1.FetchFailure{Reason: downlinkv1alpha1.FetchFailureUnknown},
			},
			wantReason: stringPtr("Unknown"),
		},
	}
	store := &k8sStore{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view := store.projectRun("c", &downlinkv1alpha1.SyntheticTestRun{Status: tc.status})
			assertStringPtr(t, "FetchFailureReason", view.FetchFailureReason, tc.wantReason)
			assertStringPtr(t, "FetchFailureMessage", view.FetchFailureMessage, tc.wantMessage)
		})
	}
}
