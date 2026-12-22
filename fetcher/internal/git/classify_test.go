package git

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

func TestClassifyGitErrors(t *testing.T) {
	cases := []struct {
		stderr string
		want   downlinkv1alpha1.FetchFailureReason
	}{
		{"fatal: couldn't find remote ref refs/heads/mian", downlinkv1alpha1.FetchFailureNotFound},
		{"remote: Repository not found.\nfatal: repository 'https://h/x.git/' not found", downlinkv1alpha1.FetchFailureNotFound},
		{"fatal: unable to access 'https://h/x.git/': The requested URL returned error: 404", downlinkv1alpha1.FetchFailureNotFound},
		{"fatal: 'x' does not appear to be a git repository", downlinkv1alpha1.FetchFailureNotFound},
		{"fatal: unable to access 'https://nope.invalid/x.git/': Could not resolve host: nope.invalid", downlinkv1alpha1.FetchFailureUnreachable},
		{"fatal: unable to access 'https://h/': Failed to connect to h port 443: Connection refused", downlinkv1alpha1.FetchFailureUnreachable},
		{"fatal: unable to access 'https://h/': Network is unreachable", downlinkv1alpha1.FetchFailureUnreachable},
		{"fatal: unable to access 'https://h/': No route to host", downlinkv1alpha1.FetchFailureUnreachable},
		{"fatal: Authentication failed for 'https://h/x.git/'", downlinkv1alpha1.FetchFailureUnauthorized},
		{"fatal: could not read Username for 'https://h': terminal prompts disabled", downlinkv1alpha1.FetchFailureUnauthorized},
		{"fatal: unable to access 'https://h/x.git/': The requested URL returned error: 401", downlinkv1alpha1.FetchFailureUnauthorized},
		{"fatal: unable to access 'https://h/x.git/': The requested URL returned error: 403", downlinkv1alpha1.FetchFailureUnauthorized},
		{"fatal: something unexpected", downlinkv1alpha1.FetchFailureUnknown},
	}
	for _, tc := range cases {
		got := classify(context.Background(), []byte(tc.stderr), errors.New("exit status 128"))
		if got.Reason != tc.want {
			t.Errorf("classify(%q) = %s, want %s", tc.stderr, got.Reason, tc.want)
		}
	}
}

func TestClassifyRedactsCredentials(t *testing.T) {
	got := classify(context.Background(), []byte("fatal: Authentication failed for 'https://user:tok@h/x.git/'"),
		errors.New("exit status 128"))
	if strings.Contains(got.Message, "tok") {
		t.Errorf("message %q contains the credential", got.Message)
	}
}

func TestClassifyTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	got := classify(ctx, nil, context.DeadlineExceeded)
	if got.Reason != downlinkv1alpha1.FetchFailureTimeout {
		t.Errorf("reason = %s, want Timeout", got.Reason)
	}
}
