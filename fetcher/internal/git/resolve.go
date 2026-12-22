package git

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"sync"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

var fullSHA = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Client resolves refs and prepares content from git repositories over http(s).
type Client struct {
	Runner   Runner
	CacheDir string

	locks sync.Map
}

func SupportedURL(url string) bool {
	return strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://")
}

// Resolve returns the full commit SHA that ref points to in the repository at url.
func (c *Client) Resolve(ctx context.Context, url, ref string) (string, error) {
	if !SupportedURL(url) {
		return "", classified(downlinkv1alpha1.FetchFailureUnknown, UnsupportedSchemeMessage)
	}
	if fullSHA.MatchString(ref) {
		return ref, nil
	}
	stdout, stderr, err := c.Runner.Run(ctx, c.CacheDir, "ls-remote", "--", url, ref, ref+"^{}")
	if err != nil {
		return "", classify(ctx, stderr, err)
	}
	if sha, ok := pickRef(parseLsRemote(stdout), ref); ok {
		return sha, nil
	}
	return "", notFoundRef(url, ref)
}

func parseLsRemote(out []byte) map[string]string {
	refs := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		sha, name, ok := strings.Cut(scanner.Text(), "\t")
		if ok {
			refs[name] = sha
		}
	}
	return refs
}

func pickRef(refs map[string]string, ref string) (string, bool) {
	candidates := []string{ref, "refs/" + ref, "refs/tags/" + ref, "refs/heads/" + ref}
	for _, name := range candidates {
		if peeled, ok := refs[name+"^{}"]; ok {
			return peeled, true
		}
		if sha, ok := refs[name]; ok {
			return sha, true
		}
	}
	return "", false
}

var abbreviatedSHA = regexp.MustCompile(`^[0-9a-f]{7,39}$`)

func notFoundRef(url, ref string) *Error {
	if abbreviatedSHA.MatchString(ref) {
		return classified(downlinkv1alpha1.FetchFailureNotFound,
			fmt.Sprintf("ref %s looks like an abbreviated commit; use a full commit SHA", ref))
	}
	return classified(downlinkv1alpha1.FetchFailureNotFound, fmt.Sprintf("couldn't find remote ref %s in %s", ref, url))
}

// RepoKey names the repository cache of a git URL.
func RepoKey(url string) string {
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:])
}

func (c *Client) lock(key string) func() {
	mu, _ := c.locks.LoadOrStore(key, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}
