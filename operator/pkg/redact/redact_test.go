package redact

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMessageRemovesSecretsAndNormalisesText(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"empty", "", ""},
		{"URL userinfo", "clone https://user:tok@host/repo.git failed", "clone https://host/repo.git failed"},
		{"presigned query string",
			"get https://bucket.s3.amazonaws.com/key?X-Amz-Signature=abc&X-Amz-Credential=def failed",
			"get https://bucket.s3.amazonaws.com/key failed"},
		{"fragment", "see https://host/p#frag now", "see https://host/p now"},
		{"signed download URL",
			"loading content from http://downlink-fetcher.downlink.svc:8080/v1/artifacts/a/b/abc.tar.gz?token=Qm9 failed",
			"loading content from http://downlink-fetcher.downlink.svc:8080/v1/artifacts/a/b/abc.tar.gz failed"},
		{"secret-like pairs", "token=abc password=xyz region=eu", "token=[REDACTED] password=[REDACTED] region=eu"},
		{"secret-like keys in any case", "X-Amz-Signature=abc Client_Secret=def",
			"X-Amz-Signature=[REDACTED] Client_Secret=[REDACTED]"},
		{"whitespace collapsed", "a\n\tb   c", "a b c"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Message(tc.in); got != tc.want {
				t.Errorf("Message(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestMessageTruncatesOnARuneBoundary(t *testing.T) {
	out := Message(strings.Repeat("é", 3000))
	if len(out) > MaxMessageBytes {
		t.Errorf("len = %d, want <= %d", len(out), MaxMessageBytes)
	}
	if !utf8.ValidString(out) {
		t.Error("truncated message is not valid UTF-8")
	}
	if !strings.HasSuffix(out, "…") {
		t.Error("truncated message does not end with an ellipsis")
	}
}

func TestMessageLeavesShortMessagesUntruncated(t *testing.T) {
	if got := Message(strings.Repeat("a", MaxMessageBytes)); len(got) != MaxMessageBytes {
		t.Errorf("len = %d, want %d", len(got), MaxMessageBytes)
	}
}

func TestURLStripsUserinfoQueryAndFragment(t *testing.T) {
	cases := map[string]string{
		"https://user:tok@host/repo.git":                        "https://host/repo.git",
		"http://svc:8080/v1/artifacts/a/b/abc.tar.gz?token=Qm9": "http://svc:8080/v1/artifacts/a/b/abc.tar.gz",
		"https://host#frag":                                     "https://host",
	}
	for in, want := range cases {
		if got := URL(in); got != want {
			t.Errorf("URL(%q) = %q, want %q", in, got, want)
		}
	}
}
