package git

import (
	"context"
	"errors"
	"strings"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/pkg/redact"
)

type stderrRule struct {
	reason  downlinkv1alpha1.FetchFailureReason
	matches []string
}

var stderrRules = []stderrRule{
	{downlinkv1alpha1.FetchFailureUnreachable, []string{"could not resolve host", "connection refused",
		"network is unreachable", "no route to host", "could not resolve hostname", "failed to connect"}},
	{downlinkv1alpha1.FetchFailureUnauthorized, []string{"authentication failed", "could not read username",
		"terminal prompts disabled", "invalid username or password", "returned error: 401", "returned error: 403",
		"permission denied (publickey", "host key verification failed"}},
	{downlinkv1alpha1.FetchFailureNotFound, []string{"couldn't find remote ref", "repository not found", "not found",
		"returned error: 404", "does not appear to be a git repository"}},
}

func classify(ctx context.Context, stderr []byte, err error) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return classified(downlinkv1alpha1.FetchFailureTimeout, "pull did not finish within the time limit")
	}
	message := redact.Message(strings.TrimSpace(string(stderr)))
	if message == "" {
		message = redact.Message(err.Error())
	}
	lower := strings.ToLower(message)
	for _, rule := range stderrRules {
		for _, match := range rule.matches {
			if strings.Contains(lower, match) {
				return classified(rule.reason, message)
			}
		}
	}
	return classified(downlinkv1alpha1.FetchFailureUnknown, message)
}
