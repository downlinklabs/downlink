package git

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

func listFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

func seedLayout(f *fixture) string {
	return f.commit(map[string]string{
		suitePass:         "ok",
		"suite/a.spec.ts": "test",
		"suite/sub/b.ts":  "b",
		"other/PASS":      "ok",
		singleSpec:        "x",
	})
}

func TestPrepareDirectoryFileAndRoot(t *testing.T) {
	f := newFixture(t)
	sha := seedLayout(f)
	client, runner := newTestClient(t)

	prepared, err := client.Prepare(context.Background(), f.url(), sha, []string{suiteDir, singleSpec, ""})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Cleanup()

	cases := map[string][]string{
		suiteDir:   {"PASS", "a.spec.ts", "sub/b.ts"},
		singleSpec: {singleSpec},
		"":         {"other/PASS", singleSpec, suitePass, "suite/a.spec.ts", "suite/sub/b.ts"},
	}
	for path, want := range cases {
		dir, ok := prepared.Dirs[path]
		if !ok {
			t.Fatalf("no prepared dir for %q", path)
		}
		if got := listFiles(t, dir); !slices.Equal(got, want) {
			t.Errorf("path %q prepared %v, want %v", path, got, want)
		}
	}
	if prepared.CommitTime.IsZero() {
		t.Error("CommitTime is zero")
	}
	if n := runner.count("fetch"); n != 1 {
		t.Errorf("git fetch ran %d times for three paths, want 1", n)
	}
	fetch := runner.argsOf("fetch")
	for _, flag := range []string{"--depth=1", "--filter=blob:none"} {
		if !slices.Contains(fetch, flag) {
			t.Errorf("fetch args %v missing %s", fetch, flag)
		}
	}
}

func TestPrepareCleanupRemovesDirectories(t *testing.T) {
	f := newFixture(t)
	sha := seedLayout(f)
	client, _ := newTestClient(t)

	prepared, err := client.Prepare(context.Background(), f.url(), sha, []string{suiteDir})
	if err != nil {
		t.Fatal(err)
	}
	dir := prepared.Dirs[suiteDir]
	prepared.Cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("prepared dir %s still exists after Cleanup", dir)
	}
}

func TestPreparePathFailures(t *testing.T) {
	f := newFixture(t)
	sha := seedLayout(f)
	client, runner := newTestClient(t)

	prepared, err := client.Prepare(context.Background(), f.url(), sha, []string{"nope", suiteDir})
	if err != nil {
		t.Fatalf("a missing path failed the whole call: %v", err)
	}
	defer prepared.Cleanup()
	var gitErr *Error
	if !errors.As(prepared.Missing["nope"], &gitErr) || gitErr.Reason != downlinkv1alpha1.FetchFailureNotFound ||
		gitErr.Message != `path "nope" not found at commit `+sha[:8] {
		t.Errorf("missing path: %v", prepared.Missing["nope"])
	}
	if _, ok := prepared.Dirs[suiteDir]; !ok {
		t.Error("the path that exists was not prepared alongside the missing one")
	}

	before := len(runner.calls)
	for _, p := range []string{"/etc", "../outside", "suite/../../outside"} {
		_, err := client.Prepare(context.Background(), f.url(), sha, []string{p})
		if !errors.As(err, &gitErr) || gitErr.Reason != downlinkv1alpha1.FetchFailureNotFound {
			t.Errorf("path %q: %v, want NotFound", p, err)
		}
	}
	if len(runner.calls) != before {
		t.Error("paths outside the repository reached the network")
	}
}

func TestPrepareTimeout(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer slow.Close()
	client, _ := newTestClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	_, err := client.Prepare(ctx, slow.URL+"/x.git", strings.Repeat("a", 40), []string{""})
	var gitErr *Error
	if !errors.As(err, &gitErr) || gitErr.Reason != downlinkv1alpha1.FetchFailureTimeout {
		t.Errorf("slow host: %v, want Timeout", err)
	}
}

func TestPrepareFetchesACommitOnlyOnce(t *testing.T) {
	f := newFixture(t)
	sha := seedLayout(f)
	client, runner := newTestClient(t)

	first, err := client.Prepare(context.Background(), f.url(), sha, []string{suiteDir})
	if err != nil {
		t.Fatal(err)
	}
	first.Cleanup()
	second, err := client.Prepare(context.Background(), f.url(), sha, []string{"other"})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Cleanup()

	if n := runner.count("fetch"); n != 1 {
		t.Errorf("git fetch ran %d times for one commit, want 1", n)
	}
	if !first.Fetched || second.Fetched {
		t.Errorf("Fetched = %v then %v, want true then false", first.Fetched, second.Fetched)
	}
	if got := listFiles(t, second.Dirs["other"]); !slices.Equal(got, []string{"PASS"}) {
		t.Errorf("second path prepared %v", got)
	}
}
