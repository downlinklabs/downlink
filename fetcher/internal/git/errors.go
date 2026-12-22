package git

import (
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

const UnsupportedSchemeMessage = "SSH sources require Downlink with git credentials support (#18)"

// Error is a classified git failure.
type Error struct {
	Reason  downlinkv1alpha1.FetchFailureReason
	Message string
}

func (e *Error) Error() string { return string(e.Reason) + ": " + e.Message }

func classified(reason downlinkv1alpha1.FetchFailureReason, message string) *Error {
	return &Error{Reason: reason, Message: message}
}
