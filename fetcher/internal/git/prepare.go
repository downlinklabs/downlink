package git

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

// Prepared is the content of one commit at a set of paths, checked out on local disk.
type Prepared struct {
	Dirs       map[string]string
	Missing    map[string]error
	Fetched    bool
	CommitTime time.Time
	Cleanup    func()
}

// CleanPath normalises a repository path, returning false for absolute paths or paths that leave the repository.
func CleanPath(p string) (string, bool) {
	if strings.HasPrefix(p, "/") {
		return "", false
	}
	cleaned := path.Clean(p)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	if cleaned == "." {
		return "", true
	}
	return cleaned, true
}

// Prepare fetches commit sha from url and returns a directory per path holding exactly that path's content.
func (c *Client) Prepare(ctx context.Context, url, sha string, paths []string) (*Prepared, error) {
	if !SupportedURL(url) {
		return nil, classified(downlinkv1alpha1.FetchFailureUnknown, UnsupportedSchemeMessage)
	}
	cleaned := make(map[string]string, len(paths))
	for _, p := range paths {
		cp, ok := CleanPath(p)
		if !ok {
			return nil, classified(downlinkv1alpha1.FetchFailureNotFound, fmt.Sprintf("path %q is outside the repository", p))
		}
		cleaned[p] = cp
	}

	repo, err := c.ensureRepo(ctx, url)
	if err != nil {
		return nil, err
	}
	unlock := c.lock(repo)
	defer unlock()

	fetched := false
	if !c.hasCommit(ctx, repo, sha) {
		if _, stderr, err := c.Runner.Run(ctx, repo, "fetch", "-q", "--depth=1", "--filter=blob:none", "--no-tags",
			"origin", sha); err != nil {
			return nil, classify(ctx, stderr, err)
		}
		fetched = true
	}
	commitTime, err := c.commitTime(ctx, repo, sha)
	if err != nil {
		return nil, err
	}

	work, err := os.MkdirTemp(c.CacheDir, "worktree-")
	if err != nil {
		return nil, err
	}
	staging, err := os.MkdirTemp(c.CacheDir, "prepared-")
	if err != nil {
		_ = os.RemoveAll(work)
		return nil, err
	}
	removeWorktree := func() {
		_, _, _ = c.Runner.Run(context.WithoutCancel(ctx), repo, "worktree", "remove", "--force", work)
		_ = os.RemoveAll(work)
	}
	cleanup := func() {
		removeWorktree()
		_ = os.RemoveAll(staging)
	}

	dirs, missing, err := c.checkout(ctx, repo, work, staging, sha, cleaned)
	removeWorktree()
	if err != nil {
		_ = os.RemoveAll(staging)
		return nil, err
	}
	return &Prepared{Dirs: dirs, Missing: missing, Fetched: fetched, CommitTime: commitTime, Cleanup: cleanup}, nil
}

func (c *Client) ensureRepo(ctx context.Context, url string) (string, error) {
	repo := filepath.Join(c.CacheDir, "repos", RepoKey(url)+".git")
	unlock := c.lock(repo)
	defer unlock()
	if _, err := os.Stat(filepath.Join(repo, "HEAD")); err == nil {
		return repo, nil
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return "", err
	}
	for _, args := range [][]string{
		{"init", "-q", "--bare"},
		{"remote", "add", "origin", url},
		{"config", "remote.origin.promisor", "true"},
		{"config", "remote.origin.partialclonefilter", "blob:none"},
	} {
		if _, stderr, err := c.Runner.Run(ctx, repo, args...); err != nil {
			_ = os.RemoveAll(repo)
			return "", classify(ctx, stderr, err)
		}
	}
	return repo, nil
}

func (c *Client) hasCommit(ctx context.Context, repo, sha string) bool {
	_, _, err := c.Runner.Run(ctx, repo, "--no-lazy-fetch", "cat-file", "-e", sha+"^{commit}")
	return err == nil
}

func (c *Client) commitTime(ctx context.Context, repo, sha string) (time.Time, error) {
	stdout, stderr, err := c.Runner.Run(ctx, repo, "show", "-s", "--format=%ct", sha)
	if err != nil {
		return time.Time{}, classify(ctx, stderr, err)
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(string(stdout)), 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse commit time of %s: %w", sha, err)
	}
	return time.Unix(seconds, 0).UTC(), nil
}

func (c *Client) objectType(ctx context.Context, repo, sha, p string) (string, bool) {
	stdout, _, err := c.Runner.Run(ctx, repo, "cat-file", "-t", sha+":"+p)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(stdout)), true
}

func (c *Client) checkout(ctx context.Context, repo, work, staging, sha string,
	paths map[string]string) (map[string]string, map[string]error, error) {
	patterns := []string{}
	whole := false
	kinds := map[string]string{}
	missing := map[string]error{}
	for original, cp := range paths {
		if cp == "" {
			whole = true
			continue
		}
		kind, ok := c.objectType(ctx, repo, sha, cp)
		if !ok {
			missing[original] = classified(downlinkv1alpha1.FetchFailureNotFound,
				fmt.Sprintf("path %q not found at commit %s", cp, sha[:8]))
			continue
		}
		kinds[cp] = kind
		if kind == "tree" {
			patterns = append(patterns, "/"+cp+"/")
		} else {
			patterns = append(patterns, "/"+cp)
		}
	}

	if _, stderr, err := c.Runner.Run(ctx, repo, "worktree", "add", "-q", "--no-checkout", "--detach", work, sha); err != nil {
		return nil, nil, classify(ctx, stderr, err)
	}
	if !whole {
		args := append([]string{"sparse-checkout", "set", "--no-cone"}, patterns...)
		if _, stderr, err := c.Runner.Run(ctx, work, args...); err != nil {
			return nil, nil, classify(ctx, stderr, err)
		}
	}
	if _, stderr, err := c.Runner.Run(ctx, work, "checkout", "-q", "--detach", sha); err != nil {
		return nil, nil, classify(ctx, stderr, err)
	}

	dirs := make(map[string]string, len(paths))
	for i, original := range slices.Sorted(maps.Keys(paths)) {
		if missing[original] != nil {
			continue
		}
		cp := paths[original]
		dest := filepath.Join(staging, strconv.Itoa(i))
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return nil, nil, err
		}
		src := filepath.Join(work, filepath.FromSlash(cp))
		var err error
		if kinds[cp] == "blob" {
			err = copyFile(src, filepath.Join(dest, path.Base(cp)))
		} else {
			err = copyTree(src, dest)
		}
		if err != nil {
			return nil, nil, err
		}
		dirs[original] = dest
	}
	return dirs, missing, nil
}

func copyTree(src, dest string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dest, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		default:
			return copyFile(p, target)
		}
	})
}

func copyFile(src, dest string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
