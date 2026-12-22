package fetcher

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/downlinklabs/downlink/fetcher/internal/git"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

// GC deletes prepared archives and repository caches that no SyntheticTest references.
type GC struct {
	Reader  client.Reader
	Store   *Store
	RepoDir string
	Grace   time.Duration
	Now     func() time.Time
}

func (g *GC) Run(ctx context.Context) error {
	tests := &downlinkv1alpha1.SyntheticTestList{}
	if err := g.Reader.List(ctx, tests); err != nil {
		return err
	}
	digests := map[string]bool{}
	repos := map[string]bool{}
	for _, test := range tests.Items {
		if source := test.Spec.Source.Git; source != nil {
			repos[git.RepoKey(source.URL)+".git"] = true
		}
		if test.Status.Source != nil {
			for _, entry := range test.Status.Source.History {
				digests[entry.Digest] = true
			}
		}
	}
	if err := g.collectBlobs(digests); err != nil {
		return err
	}
	return g.collectRepos(repos)
}

func (g *GC) collectBlobs(referenced map[string]bool) error {
	stored, err := g.Store.Digests()
	if err != nil {
		return err
	}
	for _, digest := range stored {
		if referenced[digest] || g.Store.ModifiedWithin(digest, g.Now().Add(-g.Grace)) {
			continue
		}
		if err := g.Store.Delete(digest); err != nil {
			return err
		}
	}
	return nil
}

func (g *GC) collectRepos(used map[string]bool) error {
	entries, err := os.ReadDir(g.RepoDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasSuffix(entry.Name(), ".git") || used[entry.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(g.RepoDir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// Start runs GC every interval until ctx is done.
func (g *GC) Start(ctx context.Context, interval time.Duration, log func(error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := g.Run(ctx); err != nil {
				log(err)
			}
		}
	}
}
