package controller

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

const maxFetchMessageBytes = 1024

type reasonRule struct {
	reason  downlinkv1alpha1.FetchFailureReason
	matches []string
}

var reasonRules = []reasonRule{
	{downlinkv1alpha1.FetchFailureTimeout, []string{"deadline exceeded", "i/o timeout", "context deadline", "timed out"}},
	{downlinkv1alpha1.FetchFailureUnreachable, []string{"no such host", "connection refused", "network is unreachable", "dial tcp"}},
	{downlinkv1alpha1.FetchFailureUnauthorized, []string{"accessdenied", "access denied", "403", "401", "authentication required",
		"permission denied", "invalidaccesskeyid", "signaturedoesnotmatch", "unauthorized", "forbidden"}},
	{downlinkv1alpha1.FetchFailureNotFound, []string{"nosuchkey", "nosuchbucket", "404", "not found", "does not exist",
		"couldn't find remote ref"}},
	{downlinkv1alpha1.FetchFailureInvalidBundle, []string{"gzip: invalid header", "tar:", "unexpected eof"}},
	{downlinkv1alpha1.FetchFailureUnsupportedMediaType, []string{"unsupported media type"}},
}

var artifactLoadMarkers = []string{"load artifact", "loading artifact", "download artifact", "downloading artifact"}

var (
	urlPattern        = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)
	secretPairPattern = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:token|secret|password|signature|credential)[A-Za-z0-9_.-]*)=[^\s&"',;]+`)
)

func classifyFetchFailure(workflow *wfv1.Workflow) *downlinkv1alpha1.FetchFailure {
	nodes := nodesInIDOrder(workflow)
	failure := reportedFetchFailure(nodes)
	if failure == nil {
		failure = failedFetchStep(nodes)
	}
	if failure == nil {
		failure = failedArtifactLoad(nodes)
	}
	if failure != nil {
		failure.Message = sanitiseFetchMessage(failure.Message)
	}
	return failure
}

func nodesInIDOrder(workflow *wfv1.Workflow) []wfv1.NodeStatus {
	ids := make([]string, 0, len(workflow.Status.Nodes))
	for id := range workflow.Status.Nodes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	nodes := make([]wfv1.NodeStatus, 0, len(ids))
	for _, id := range ids {
		nodes = append(nodes, workflow.Status.Nodes[id])
	}
	return nodes
}

func reportedFetchFailure(nodes []wfv1.NodeStatus) *downlinkv1alpha1.FetchFailure {
	for _, node := range nodes {
		reason := outputParameter(node, builderpkg.SourceFetchReasonParameter)
		if reason == "" {
			continue
		}
		failure := &downlinkv1alpha1.FetchFailure{Reason: knownReasonOrUnknown(reason)}
		failure.Message = outputParameter(node, builderpkg.SourceFetchMessageParameter)
		if failure.Message == "" {
			failure.Message = node.Message
		}
		return failure
	}
	return nil
}

func failedFetchStep(nodes []wfv1.NodeStatus) *downlinkv1alpha1.FetchFailure {
	for _, node := range nodes {
		if node.TemplateName == builderpkg.SourceFetchTemplate && nodeFailed(node) {
			reason, ok := reasonFromMessage(node.Message)
			if !ok {
				reason = downlinkv1alpha1.FetchFailureUnknown
			}
			return &downlinkv1alpha1.FetchFailure{Reason: reason, Message: node.Message}
		}
	}
	return nil
}

func failedArtifactLoad(nodes []wfv1.NodeStatus) *downlinkv1alpha1.FetchFailure {
	for _, node := range nodes {
		if node.TemplateName != builderpkg.TestRunTemplate || !nodeFailed(node) || !mentionsArtifactLoad(node.Message) {
			continue
		}
		if reason, ok := reasonFromMessage(node.Message); ok {
			return &downlinkv1alpha1.FetchFailure{Reason: reason, Message: node.Message}
		}
	}
	return nil
}

func mentionsArtifactLoad(message string) bool {
	lower := strings.ToLower(message)
	return slices.ContainsFunc(artifactLoadMarkers, func(marker string) bool { return strings.Contains(lower, marker) })
}

func reasonFromMessage(message string) (downlinkv1alpha1.FetchFailureReason, bool) {
	lower := strings.ToLower(message)
	for _, rule := range reasonRules {
		for _, match := range rule.matches {
			if strings.Contains(lower, match) {
				return rule.reason, true
			}
		}
	}
	return "", false
}

func sanitiseFetchMessage(message string) string {
	message = urlPattern.ReplaceAllStringFunc(message, stripURLSecrets)
	message = secretPairPattern.ReplaceAllString(message, "${1}=[REDACTED]")
	message = strings.Join(strings.Fields(message), " ")
	return truncateBytes(message, maxFetchMessageBytes)
}

func stripURLSecrets(url string) string {
	if i := strings.IndexAny(url, "?#"); i >= 0 {
		url = url[:i]
	}
	scheme, rest, _ := strings.Cut(url, "://")
	authority, path, hasPath := strings.Cut(rest, "/")
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}
	if hasPath {
		return scheme + "://" + authority + "/" + path
	}
	return scheme + "://" + authority
}

func truncateBytes(message string, limit int) string {
	if len(message) <= limit {
		return message
	}
	const ellipsis = "…"
	cut := limit - len(ellipsis)
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut] + ellipsis
}

func nodeFailed(node wfv1.NodeStatus) bool {
	return node.Phase == wfv1.NodeFailed || node.Phase == wfv1.NodeError
}

func outputParameter(node wfv1.NodeStatus, name string) string {
	if node.Outputs == nil {
		return ""
	}
	for _, parameter := range node.Outputs.Parameters {
		if parameter.Name == name && parameter.Value != nil {
			return parameter.Value.String()
		}
	}
	return ""
}

func knownReasonOrUnknown(reason string) downlinkv1alpha1.FetchFailureReason {
	if r := downlinkv1alpha1.FetchFailureReason(reason); r.IsKnown() {
		return r
	}
	return downlinkv1alpha1.FetchFailureUnknown
}
