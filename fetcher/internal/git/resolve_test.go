package git

import (
	"context"
	"errors"
	"strings"
	"testing"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

func TestResolveBranchToFullCommit(t *testing.T) {
	f := newFixture(t)
	want := f.commit(map[string]string{suitePass: "ok"})
	client, _ := newTestClient(t)

	got, err := client.Resolve(context.Background(), f.url(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("Resolve(main) = %q, want %q", got, want)
	}
}

func TestResolveFullSHAWithoutNetwork(t *testing.T) {
	client, runner := newTestClient(t)
	sha := "0123456789abcdef0123456789abcdef01234567"

	got, err := client.Resolve(context.Background(), "https://example.invalid/tests.git", sha)
	if err != nil {
		t.Fatal(err)
	}
	if got != sha {
		t.Errorf("Resolve(sha) = %q, want %q", got, sha)
	}
	if n := len(runner.calls); n != 0 {
		t.Errorf("Resolve(sha) ran git %d times, want 0", n)
	}
}

func TestResolveRejectsNonHTTPSchemes(t *testing.T) {
	client, runner := newTestClient(t)
	for _, url := range []string{"ssh://git@example.com/tests.git", "git@example.com:org/tests.git", "git://example.com/tests.git"} {
		_, err := client.Resolve(context.Background(), url, "main")
		var gitErr *Error
		if !errors.As(err, &gitErr) {
			t.Fatalf("Resolve(%q) error = %v, want *Error", url, err)
		}
		if gitErr.Reason != downlinkv1alpha1.FetchFailureUnknown || gitErr.Message != UnsupportedSchemeMessage {
			t.Errorf("Resolve(%q) = %v / %q", url, gitErr.Reason, gitErr.Message)
		}
	}
	if len(runner.calls) != 0 {
		t.Errorf("unsupported schemes ran git %d times, want 0", len(runner.calls))
	}
}

func TestResolveTags(t *testing.T) {
	f := newFixture(t)
	f.commit(map[string]string{suitePass: "ok"})
	annotated := f.tag("v1", true)
	f.commit(map[string]string{suitePass: "v2"})
	lightweight := f.tag("v2", false)
	client, _ := newTestClient(t)

	for ref, want := range map[string]string{"v1": annotated, "v2": lightweight} {
		got, err := client.Resolve(context.Background(), f.url(), ref)
		if err != nil {
			t.Fatalf("Resolve(%s): %v", ref, err)
		}
		if got != want {
			t.Errorf("Resolve(%s) = %q, want commit %q", ref, got, want)
		}
	}
}

func TestResolvePrefersATagOverABranchOfTheSameName(t *testing.T) {
	f := newFixture(t)
	tagged := f.commit(map[string]string{suitePass: "ok"})
	f.tag("release", true)
	branchHead := f.commit(map[string]string{suitePass: "later"})
	f.git(f.work, "push", "-q", f.root+"/tests.git", "HEAD:refs/heads/release")
	client, _ := newTestClient(t)

	got, err := client.Resolve(context.Background(), f.url(), "release")
	if err != nil {
		t.Fatal(err)
	}
	if got != tagged || got == branchHead {
		t.Errorf("Resolve(release) = %q, want the tag's commit %q (branch head %q)", got, tagged, branchHead)
	}
}

func TestResolveFailures(t *testing.T) {
	f := newFixture(t)
	f.commit(map[string]string{suitePass: "ok"})
	client, _ := newTestClient(t)

	cases := []struct {
		name, url, ref, message string
		reason                  downlinkv1alpha1.FetchFailureReason
	}{
		{"missing ref", f.url(), "no-such-branch", "couldn't find remote ref no-such-branch", downlinkv1alpha1.FetchFailureNotFound},
		{"abbreviated SHA", f.url(), "3f2a9c1", "ref 3f2a9c1 looks like an abbreviated commit; use a full commit SHA",
			downlinkv1alpha1.FetchFailureNotFound},
		{"missing repository", f.srv.URL + "/missing.git", "main", "", downlinkv1alpha1.FetchFailureNotFound},
		{"unresolvable host", "https://nope.invalid/x.git", "main", "", downlinkv1alpha1.FetchFailureUnreachable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.Resolve(context.Background(), tc.url, tc.ref)
			var gitErr *Error
			if !errors.As(err, &gitErr) {
				t.Fatalf("error = %v, want *Error", err)
			}
			if gitErr.Reason != tc.reason {
				t.Errorf("reason = %s (%s), want %s", gitErr.Reason, gitErr.Message, tc.reason)
			}
			if tc.message != "" && !strings.Contains(gitErr.Message, tc.message) {
				t.Errorf("message = %q, want it to contain %q", gitErr.Message, tc.message)
			}
		})
	}
}
