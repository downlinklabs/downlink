package controller

import (
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

const (
	sourcePendingMessage = "waiting for the fetcher to prepare this source"
	shortRevisionLength  = 12
)

func shortRevision(revision string) string {
	if len(revision) > shortRevisionLength {
		return revision[:shortRevisionLength]
	}
	return revision
}

func sourceReadyCondition(test *downlinkv1alpha1.SyntheticTest) metav1.Condition {
	condition := metav1.Condition{
		Type:               downlinkv1alpha1.ConditionSourceReady,
		ObservedGeneration: test.Generation,
		Status:             metav1.ConditionUnknown,
		Reason:             downlinkv1alpha1.ReasonPending,
		Message:            sourcePendingMessage,
	}
	source := test.Status.Source
	if source == nil {
		return condition
	}
	servingCurrent := source.Revision != "" && source.SourceHash == downlinkv1alpha1.ExternalSourceHash(test.Spec.Source)

	switch {
	case source.LastError != nil && source.ObservedGeneration == test.Generation:
		condition.Status = metav1.ConditionFalse
		condition.Reason = string(source.LastError.Reason)
		condition.Message = source.LastError.Message
		if servingCurrent {
			condition.Message += "; still serving last good revision " + shortRevision(source.Revision)
		}
	case source.LastError == nil && servingCurrent:
		condition.Status = metav1.ConditionTrue
		condition.Reason = downlinkv1alpha1.ReasonReady
		condition.Message = fmt.Sprintf("revision %s from ref %s", shortRevision(source.Revision), test.Spec.Source.Git.Ref)
	}
	return condition
}
