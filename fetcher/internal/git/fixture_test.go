package git

import (
	"context"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type fixture struct {
	t    *testing.T
	root string
	work string
	srv  *httptest.Server
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	f := &fixture{t: t, root: root, work: t.TempDir()}
	f.git(root, "init", "-q", "--bare", "-b", "main", "tests.git")
	f.git(filepath.Join(root, "tests.git"), "config", "uploadpack.allowFilter", "true")
	f.git(filepath.Join(root, "tests.git"), "config", "uploadpack.allowAnySHA1InWant", "true")
	f.git(f.work, "init", "-q", "-b", "main")
	f.git(f.work, "config", "user.email", "t@downlink.test")
	f.git(f.work, "config", "user.name", "t")
	f.srv = httptest.NewServer(&cgi.Handler{
		Path: gitPath,
		Args: []string{"http-backend"},
		Env:  []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"},
	})
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fixture) url() string { return f.srv.URL + "/tests.git" }

func (f *fixture) git(dir string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+f.work)
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) commit(files map[string]string) string {
	f.t.Helper()
	for path, content := range files {
		full := filepath.Join(f.work, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
	f.git(f.work, "add", "-A")
	f.git(f.work, "commit", "-q", "-m", "c")
	f.git(f.work, "push", "-q", filepath.Join(f.root, "tests.git"), "main")
	return f.git(f.work, "rev-parse", "HEAD")
}

func (f *fixture) tag(name string, annotated bool) string {
	f.t.Helper()
	if annotated {
		f.git(f.work, "tag", "-a", name, "-m", name)
	} else {
		f.git(f.work, "tag", name)
	}
	f.git(f.work, "push", "-q", filepath.Join(f.root, "tests.git"), "refs/tags/"+name)
	return f.git(f.work, "rev-parse", name+"^{commit}")
}

type countingRunner struct {
	inner Runner
	mu    sync.Mutex
	calls [][]string
}

func (c *countingRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
	c.mu.Lock()
	c.calls = append(c.calls, args)
	c.mu.Unlock()
	return c.inner.Run(ctx, dir, args...)
}

func (c *countingRunner) count(subcommand string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, call := range c.calls {
		for _, arg := range call {
			if arg == subcommand {
				n++
				break
			}
		}
	}
	return n
}

func (c *countingRunner) argsOf(subcommand string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, call := range c.calls {
		for _, arg := range call {
			if arg == subcommand {
				return call
			}
		}
	}
	return nil
}

func newTestClient(t *testing.T) (*Client, *countingRunner) {
	runner := &countingRunner{inner: NewExecRunner(t.TempDir())}
	return &Client{Runner: runner, CacheDir: t.TempDir()}, runner
}
