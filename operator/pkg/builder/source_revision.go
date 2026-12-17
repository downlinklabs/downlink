package builder

import (
	"crypto/sha256"
	"encoding/hex"
)

const (
	SourceTypeAnnotation       = "downlinklabs.io/source-type"
	SourceRevisionAnnotation   = "downlinklabs.io/source-revision"
	SourceGenerationAnnotation = "downlinklabs.io/source-generation"
	SourceRevisionParameter    = "source-revision"

	SourceFetchTemplate         = "fetch-source"
	TestRunTemplate             = "run"
	SourceFetchReasonParameter  = "source-fetch-reason"
	SourceFetchMessageParameter = "source-fetch-message"

	maxConfigMapNameLength      = 253
	inlineSourceNameDigestChars = 10
	inlineSourceNameInfix       = "-source-"
)

func InlineRevision(inline string) string {
	return "sha256:" + inlineDigest(inline)
}

func InlineSourceConfigMapName(testName, inline string) string {
	suffix := inlineSourceNameInfix + inlineDigest(inline)[:inlineSourceNameDigestChars]
	if maxPrefix := maxConfigMapNameLength - len(suffix); len(testName) > maxPrefix {
		testName = testName[:maxPrefix]
	}
	return testName + suffix
}

func inlineDigest(inline string) string {
	sum := sha256.Sum256([]byte(inline))
	return hex.EncodeToString(sum[:])
}
