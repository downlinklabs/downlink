package v1alpha1

import (
	"regexp"
	"testing"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const preparedRevision = "abc"

var sourceHashPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func gitSource(url, ref, path, secret string) SyntheticTestSource {
	git := &GitSource{URL: url, Ref: ref, Path: path}
	if secret != "" {
		git.SecretRef = &v1.LocalObjectReference{Name: secret}
	}
	return SyntheticTestSource{Git: git}
}

func TestExternalSourceHashFormatAndStability(t *testing.T) {
	source := gitSource("https://example.com/tests.git", "main", "suite", "")
	first := ExternalSourceHash(source)
	if !sourceHashPattern.MatchString(first) {
		t.Fatalf("ExternalSourceHash() = %q, want sha256:<64 hex>", first)
	}
	if second := ExternalSourceHash(gitSource("https://example.com/tests.git", "main", "suite", "")); second != first {
		t.Errorf("hash of an identical source changed: %q != %q", second, first)
	}
}

func TestExternalSourceHashChangesWithEachField(t *testing.T) {
	base := ExternalSourceHash(gitSource("https://example.com/tests.git", "main", "suite", ""))
	variants := map[string]SyntheticTestSource{
		"url":       gitSource("https://example.com/other.git", "main", "suite", ""),
		"ref":       gitSource("https://example.com/tests.git", "release", "suite", ""),
		"path":      gitSource("https://example.com/tests.git", "main", "other", ""),
		"secretRef": gitSource("https://example.com/tests.git", "main", "suite", "creds"),
	}
	for field, source := range variants {
		if ExternalSourceHash(source) == base {
			t.Errorf("changing %s did not change the hash", field)
		}
	}
}

func TestExternalSourceHashInlineIsEmpty(t *testing.T) {
	if got := ExternalSourceHash(SyntheticTestSource{Inline: "test()"}); got != "" {
		t.Errorf("ExternalSourceHash(inline) = %q, want empty", got)
	}
}

func schedulableTest(supported metav1.ConditionStatus, status *SourceStatus) *SyntheticTest {
	test := &SyntheticTest{Spec: SyntheticTestSpec{Source: gitSource("https://example.com/tests.git", "main", "", "")}}
	test.Status.Source = status
	test.Status.Conditions = []metav1.Condition{{Type: ConditionSourceSupported, Status: supported}}
	return test
}

func TestSchedulable(t *testing.T) {
	current := ExternalSourceHash(gitSource("https://example.com/tests.git", "main", "", ""))
	stale := ExternalSourceHash(gitSource("https://example.com/tests.git", "old", "", ""))
	cases := []struct {
		name string
		test *SyntheticTest
		want bool
	}{
		{"no source status", schedulableTest(metav1.ConditionTrue, nil), false},
		{"revision for a stale declaration", schedulableTest(metav1.ConditionTrue,
			&SourceStatus{Revision: preparedRevision, SourceHash: stale}), false},
		{"no revision yet", schedulableTest(metav1.ConditionTrue, &SourceStatus{SourceHash: current}), false},
		{"source type unsupported", schedulableTest(metav1.ConditionFalse,
			&SourceStatus{Revision: preparedRevision, SourceHash: current}), false},
		{"ready on the current declaration", schedulableTest(metav1.ConditionTrue,
			&SourceStatus{Revision: preparedRevision, SourceHash: current}), true},
		{"inline", &SyntheticTest{Spec: SyntheticTestSpec{Source: SyntheticTestSource{Inline: "test()"}}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Schedulable(tc.test); got != tc.want {
				t.Errorf("Schedulable() = %v, want %v", got, tc.want)
			}
		})
	}
}
