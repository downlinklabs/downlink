package controller

import (
	"os"
	"strings"
	"unicode/utf8"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

type templateNode struct {
	id       string
	template string
	phase    wfv1.NodePhase
	message  string
	params   map[string]string
}

func fetchNode(id string, phase wfv1.NodePhase, message string) templateNode {
	return templateNode{id: id, template: builderpkg.SourceFetchTemplate, phase: phase, message: message}
}

func runNode(id string, phase wfv1.NodePhase, message string) templateNode {
	return templateNode{id: id, template: builderpkg.TestRunTemplate, phase: phase, message: message}
}

func (n templateNode) reporting(reason, message string) templateNode {
	n.params = map[string]string{builderpkg.SourceFetchReasonParameter: reason}
	if message != "" {
		n.params[builderpkg.SourceFetchMessageParameter] = message
	}
	return n
}

func workflowWithNodes(phase wfv1.WorkflowPhase, nodes ...templateNode) *wfv1.Workflow {
	wf := &wfv1.Workflow{
		ObjectMeta: metav1.ObjectMeta{Name: "wf"},
		Status:     wfv1.WorkflowStatus{Phase: phase, Nodes: wfv1.Nodes{}},
	}
	for _, n := range nodes {
		status := wfv1.NodeStatus{ID: n.id, Type: wfv1.NodeTypePod, TemplateName: n.template, Phase: n.phase, Message: n.message}
		if len(n.params) > 0 {
			status.Outputs = &wfv1.Outputs{}
			for name, value := range n.params {
				status.Outputs.Parameters = append(status.Outputs.Parameters, wfv1.Parameter{Name: name, Value: wfv1.AnyStringPtr(value)})
			}
		}
		wf.Status.Nodes[n.id] = status
	}
	return wf
}

func withRunInputArtifact(wf *wfv1.Workflow) *wfv1.Workflow {
	wf.Spec.Templates = append(wf.Spec.Templates, wfv1.Template{
		Name:   builderpkg.TestRunTemplate,
		Inputs: wfv1.Inputs{Artifacts: wfv1.Artifacts{{Name: "tests", Path: "/tests"}}},
	})
	return wf
}

func fetchFailure(reason downlinkv1alpha1.FetchFailureReason, message string) *downlinkv1alpha1.FetchFailure {
	return &downlinkv1alpha1.FetchFailure{Reason: reason, Message: message}
}

var _ = Describe("classifyFetchFailure", func() {
	DescribeTable("classifies a completed workflow",
		func(wf *wfv1.Workflow, expected *downlinkv1alpha1.FetchFailure) {
			Expect(classifyFetchFailure(wf)).To(Equal(expected))
		},
		Entry("succeeded workflow with no fetch nodes",
			workflowWithNodes(wfv1.WorkflowSucceeded, runNode("a", wfv1.NodeSucceeded, "")),
			nil),
		Entry("a failed test pod is a test failure",
			workflowWithNodes(wfv1.WorkflowFailed, runNode("a", wfv1.NodeFailed, "Error (exit code 1)")),
			nil),
		Entry("a fetch step reporting a reason and message",
			workflowWithNodes(wfv1.WorkflowFailed,
				fetchNode("a", wfv1.NodeFailed, "exit code 1").reporting("Unauthorized", "token rejected")),
			fetchFailure(downlinkv1alpha1.FetchFailureUnauthorized, "token rejected")),
		Entry("a reported reason counts on any template",
			workflowWithNodes(wfv1.WorkflowFailed,
				runNode("a", wfv1.NodeFailed, "exit code 1").reporting("NotFound", "no such ref")),
			fetchFailure(downlinkv1alpha1.FetchFailureNotFound, "no such ref")),
		Entry("an unrecognised reported reason is Unknown",
			workflowWithNodes(wfv1.WorkflowFailed,
				fetchNode("a", wfv1.NodeFailed, "exit code 1").reporting("Bogus", "odd")),
			fetchFailure(downlinkv1alpha1.FetchFailureUnknown, "odd")),
		Entry("a reported reason without a message falls back to the node message",
			workflowWithNodes(wfv1.WorkflowFailed,
				fetchNode("a", wfv1.NodeFailed, "exit code 1").reporting("NotFound", "")),
			fetchFailure(downlinkv1alpha1.FetchFailureNotFound, "exit code 1")),
		Entry("a failed fetch step without a reason is Unknown",
			workflowWithNodes(wfv1.WorkflowFailed, fetchNode("a", wfv1.NodeFailed, "exit code 1")),
			fetchFailure(downlinkv1alpha1.FetchFailureUnknown, "exit code 1")),
		Entry("a fetch step in Error is treated like Failed",
			workflowWithNodes(wfv1.WorkflowError, fetchNode("a", wfv1.NodeError, "exit code 2")),
			fetchFailure(downlinkv1alpha1.FetchFailureUnknown, "exit code 2")),
		Entry("content placed then tests failed is a test failure",
			workflowWithNodes(wfv1.WorkflowFailed,
				fetchNode("a", wfv1.NodeSucceeded, ""),
				runNode("b", wfv1.NodeFailed, "Error (exit code 1)")),
			nil),
		Entry("a reported reason takes precedence over a failed fetch step's message",
			workflowWithNodes(wfv1.WorkflowFailed,
				fetchNode("a", wfv1.NodeFailed, "exit code 1"),
				runNode("b", wfv1.NodeFailed, "").reporting("Timeout", "took too long")),
			fetchFailure(downlinkv1alpha1.FetchFailureTimeout, "took too long")),
	)

	It("picks the reported reason of the lowest node ID when several nodes report one", func() {
		wf := workflowWithNodes(wfv1.WorkflowFailed,
			fetchNode("wf-c", wfv1.NodeFailed, "").reporting("Timeout", "c"),
			fetchNode("wf-a", wfv1.NodeFailed, "").reporting("NotFound", "a"),
			fetchNode("wf-b", wfv1.NodeFailed, "").reporting("Unauthorized", "b"),
		)
		for range 20 {
			Expect(classifyFetchFailure(wf)).To(Equal(fetchFailure(downlinkv1alpha1.FetchFailureNotFound, "a")))
		}
	})
})

const (
	argoMessagesFile = "testdata/argo-messages.yaml"
	notAFetchFailure = "none"
)

type argoMessage struct {
	Name    string `json:"name"`
	Node    string `json:"node"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type argoMessageFixtures struct {
	Messages []argoMessage `json:"messages"`
}

func loadArgoMessages() []argoMessage {
	data, err := os.ReadFile(argoMessagesFile)
	Expect(err).NotTo(HaveOccurred())
	var fixtures argoMessageFixtures
	Expect(yaml.UnmarshalStrict(data, &fixtures)).To(Succeed())
	Expect(fixtures.Messages).NotTo(BeEmpty())
	return fixtures.Messages
}

func argoMessageNamed(name string) string {
	for _, m := range loadArgoMessages() {
		if m.Name == name {
			return m.Message
		}
	}
	Fail("no Argo message fixture named " + name)
	return ""
}

var _ = Describe("classifyFetchFailure on captured Argo messages", func() {
	It("classifies every captured message on its node as expected", func() {
		for _, m := range loadArgoMessages() {
			Expect(m.Name).NotTo(BeEmpty())
			Expect(m.Message).NotTo(BeEmpty(), m.Name)
			Expect(m.Node).To(BeElementOf(builderpkg.TestRunTemplate, builderpkg.SourceFetchTemplate), m.Name)
			node := templateNode{id: "a", template: m.Node, phase: wfv1.NodeFailed, message: m.Message}
			wf := withRunInputArtifact(workflowWithNodes(wfv1.WorkflowFailed, node))
			failure := classifyFetchFailure(wf)
			if m.Reason == notAFetchFailure {
				Expect(failure).To(BeNil(), m.Name)
				continue
			}
			Expect(failure).NotTo(BeNil(), m.Name)
			Expect(failure.Reason).To(Equal(downlinkv1alpha1.FetchFailureReason(m.Reason)), m.Name)
		}
	})

	It("infers the reason for a failed fetch step that reported none", func() {
		wf := workflowWithNodes(wfv1.WorkflowFailed, fetchNode("a", wfv1.NodeFailed, argoMessageNamed("s3-endpoint-down")))
		Expect(classifyFetchFailure(wf).Reason).To(Equal(downlinkv1alpha1.FetchFailureUnreachable))
	})

	It("does not treat an init failure as a fetch failure when the test pod has no input artifacts", func() {
		wf := workflowWithNodes(wfv1.WorkflowFailed, runNode("a", wfv1.NodeFailed, argoMessageNamed("s3-missing-key")))
		Expect(classifyFetchFailure(wf)).To(BeNil())
	})

	It("classifies an unrecognised init failure on a test pod with input artifacts as Unknown", func() {
		wf := withRunInputArtifact(workflowWithNodes(wfv1.WorkflowFailed,
			runNode("a", wfv1.NodeFailed, "init: Error (exit code 64): something new went wrong")))
		Expect(classifyFetchFailure(wf)).To(Equal(fetchFailure(downlinkv1alpha1.FetchFailureUnknown,
			"init: Error (exit code 64): something new went wrong")))
	})

	It("sanitises the message it returns", func() {
		message := `init: Error (exit code 64): artifact tests failed to load: failed to get file: Get "https://team-tests.s3.amazonaws.com/checkout/tests.tgz?X-Amz-Signature=abc&X-Amz-Credential=def": AccessDenied`
		wf := withRunInputArtifact(workflowWithNodes(wfv1.WorkflowFailed, runNode("a", wfv1.NodeFailed, message)))
		failure := classifyFetchFailure(wf)
		Expect(failure.Reason).To(Equal(downlinkv1alpha1.FetchFailureUnauthorized))
		Expect(failure.Message).NotTo(ContainSubstring("X-Amz"))
		Expect(failure.Message).To(ContainSubstring("https://team-tests.s3.amazonaws.com/checkout/tests.tgz"))
	})

	It("sanitises a reported message", func() {
		wf := workflowWithNodes(wfv1.WorkflowFailed,
			fetchNode("a", wfv1.NodeFailed, "").reporting("Unauthorized", "pull from https://bot:s3cr3t@registry.example.com/tests failed"))
		Expect(classifyFetchFailure(wf).Message).To(Equal("pull from https://registry.example.com/tests failed"))
	})
})

var _ = Describe("reasonFromMessage", func() {
	DescribeTable("maps message text to a reason",
		func(message string, expected downlinkv1alpha1.FetchFailureReason, ok bool) {
			reason, matched := reasonFromMessage(message)
			Expect(matched).To(Equal(ok))
			Expect(reason).To(Equal(expected))
		},
		Entry("deadline exceeded", "context deadline exceeded", downlinkv1alpha1.FetchFailureTimeout, true),
		Entry("i/o timeout", "read tcp: i/o timeout", downlinkv1alpha1.FetchFailureTimeout, true),
		Entry("timed out", "request timed out", downlinkv1alpha1.FetchFailureTimeout, true),
		Entry("no such host", "lookup x: no such host", downlinkv1alpha1.FetchFailureUnreachable, true),
		Entry("connection refused", "connect: connection refused", downlinkv1alpha1.FetchFailureUnreachable, true),
		Entry("network unreachable", "connect: network is unreachable", downlinkv1alpha1.FetchFailureUnreachable, true),
		Entry("access denied", "AccessDenied: Access Denied", downlinkv1alpha1.FetchFailureUnauthorized, true),
		Entry("401", "status code: 401", downlinkv1alpha1.FetchFailureUnauthorized, true),
		Entry("authentication required", "authentication required", downlinkv1alpha1.FetchFailureUnauthorized, true),
		Entry("invalid access key", "InvalidAccessKeyId", downlinkv1alpha1.FetchFailureUnauthorized, true),
		Entry("no such bucket", "NoSuchBucket", downlinkv1alpha1.FetchFailureNotFound, true),
		Entry("404", "status code: 404", downlinkv1alpha1.FetchFailureNotFound, true),
		Entry("repository not found", "remote: Repository not found.", downlinkv1alpha1.FetchFailureNotFound, true),
		Entry("missing ref", "couldn't find remote ref main", downlinkv1alpha1.FetchFailureNotFound, true),
		Entry("tar error", "tar: invalid tar header", downlinkv1alpha1.FetchFailureInvalidBundle, true),
		Entry("illegal archive path", "illegal file path: ./", downlinkv1alpha1.FetchFailureInvalidBundle, true),
		Entry("pod deadline", "Pod was active on the node longer than the specified deadline", downlinkv1alpha1.FetchFailureTimeout, true),
		Entry("S3 signature mismatch", "The request signature we calculated does not match the signature you provided.", downlinkv1alpha1.FetchFailureUnauthorized, true),
		Entry("unsupported media type", "Unsupported Media Type", downlinkv1alpha1.FetchFailureUnsupportedMediaType, true),
		Entry("case-insensitive", "CONNECTION REFUSED", downlinkv1alpha1.FetchFailureUnreachable, true),
		Entry("earlier rows win", "403 after i/o timeout", downlinkv1alpha1.FetchFailureTimeout, true),
		Entry("unrecognised text", "Error (exit code 1)", downlinkv1alpha1.FetchFailureReason(""), false),
	)
})

var _ = Describe("sanitiseFetchMessage", func() {
	DescribeTable("removes secrets and normalises text",
		func(in, expected string) {
			Expect(sanitiseFetchMessage(in)).To(Equal(expected))
		},
		Entry("empty", "", ""),
		Entry("URL userinfo", "clone https://user:tok@host/repo.git failed", "clone https://host/repo.git failed"),
		Entry("presigned query string", "get https://bucket.s3.amazonaws.com/key?X-Amz-Signature=abc&X-Amz-Credential=def failed",
			"get https://bucket.s3.amazonaws.com/key failed"),
		Entry("fragment", "see https://host/p#frag now", "see https://host/p now"),
		Entry("secret-like pairs", "token=abc password=xyz region=eu", "token=[REDACTED] password=[REDACTED] region=eu"),
		Entry("secret-like keys in any case", "X-Amz-Signature=abc Client_Secret=def", "X-Amz-Signature=[REDACTED] Client_Secret=[REDACTED]"),
		Entry("whitespace collapsed", "a\n\tb   c", "a b c"),
	)

	It("truncates long messages to at most 1024 bytes on a rune boundary", func() {
		long := strings.Repeat("é", 3000)
		out := sanitiseFetchMessage(long)
		Expect(len(out)).To(BeNumerically("<=", 1024))
		Expect(utf8.ValidString(out)).To(BeTrue())
		Expect(out).To(HaveSuffix("…"))
	})

	It("leaves short messages untruncated", func() {
		Expect(sanitiseFetchMessage(strings.Repeat("a", 1024))).To(HaveLen(1024))
	})
})
