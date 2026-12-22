package controller

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

var _ = Describe("sourceReadyCondition", func() {
	const generation = 4
	gitTest := func(source *downlinkv1alpha1.SourceStatus) *downlinkv1alpha1.SyntheticTest {
		st := newSyntheticTest("ready", downlinkv1alpha1.SyntheticTestSource{
			Git: &downlinkv1alpha1.GitSource{URL: testGitURL, Ref: testGitRef},
		})
		st.Generation = generation
		st.Status.Source = source
		return st
	}
	current := downlinkv1alpha1.ExternalSourceHash(gitTest(nil).Spec.Source)
	notFound := &downlinkv1alpha1.SourceError{Reason: downlinkv1alpha1.FetchFailureNotFound,
		Message: "couldn't find remote ref mian in " + testGitURL}

	DescribeTable("derives SourceReady from status.source",
		func(source *downlinkv1alpha1.SourceStatus, status metav1.ConditionStatus, reason, message string) {
			cond := sourceReadyCondition(gitTest(source))
			Expect(cond.Type).To(Equal(downlinkv1alpha1.ConditionSourceReady))
			Expect(cond.ObservedGeneration).To(Equal(int64(generation)))
			Expect(cond.Status).To(Equal(status))
			Expect(cond.Reason).To(Equal(reason))
			Expect(cond.Message).To(Equal(message))
		},
		Entry("no status.source yet", nil,
			metav1.ConditionUnknown, downlinkv1alpha1.ReasonPending, sourcePendingMessage),
		Entry("revision for a stale declaration", &downlinkv1alpha1.SourceStatus{
			ObservedGeneration: generation - 1, Revision: gitRevision, SourceHash: "sha256:old"},
			metav1.ConditionUnknown, downlinkv1alpha1.ReasonPending, sourcePendingMessage),
		Entry("failure with no revision for this declaration", &downlinkv1alpha1.SourceStatus{
			ObservedGeneration: generation, LastError: notFound},
			metav1.ConditionFalse, "NotFound", notFound.Message),
		Entry("failure while still serving a last good revision", &downlinkv1alpha1.SourceStatus{
			ObservedGeneration: generation, Revision: gitRevision, SourceHash: current, LastError: notFound},
			metav1.ConditionFalse, "NotFound", notFound.Message+"; still serving last good revision 3f2a9c1d5e8b"),
		Entry("failure from before the last spec change", &downlinkv1alpha1.SourceStatus{
			ObservedGeneration: generation - 1, LastError: notFound},
			metav1.ConditionUnknown, downlinkv1alpha1.ReasonPending, sourcePendingMessage),
		Entry("ready", &downlinkv1alpha1.SourceStatus{
			ObservedGeneration: generation, Revision: gitRevision, SourceHash: current},
			metav1.ConditionTrue, downlinkv1alpha1.ReasonReady, "revision 3f2a9c1d5e8b from ref main"),
	)
})
