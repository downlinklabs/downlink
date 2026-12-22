package fetcher

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/downlinklabs/downlink/fetcher/internal/git"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

func newGC(t *testing.T, store *Store, tests ...*downlinkv1alpha1.SyntheticTest) *GC {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := downlinkv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	builder := fake.NewClientBuilder().WithScheme(scheme)
	for _, test := range tests {
		builder = builder.WithObjects(test)
	}
	return &GC{Reader: builder.Build(), Store: store, RepoDir: filepath.Join(store.Dir, "repos"), Grace: time.Minute,
		Now: func() time.Time { return time.Now().Add(time.Hour) }}
}

func gitTestWithHistory(name, url string, digests ...string) *downlinkv1alpha1.SyntheticTest {
	test := &downlinkv1alpha1.SyntheticTest{}
	test.Name, test.Namespace = name, testNamespace
	test.Spec.Source.Git = &downlinkv1alpha1.GitSource{URL: url, Ref: "main"}
	test.Status.Source = &downlinkv1alpha1.SourceStatus{}
	for _, d := range digests {
		test.Status.Source.History = append(test.Status.Source.History, downlinkv1alpha1.SourceRevision{Digest: d})
	}
	return test
}

func TestGCDeletesUnreferencedBlobs(t *testing.T) {
	store := &Store{Dir: t.TempDir()}
	kept, _ := store.Put([]byte("kept"))
	dropped, _ := store.Put([]byte("dropped"))
	gc := newGC(t, store, gitTestWithHistory(testName, "https://example.test/a.git", kept))

	if err := gc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !store.Has(kept) {
		t.Error("referenced blob was deleted")
	}
	if store.Has(dropped) {
		t.Error("unreferenced blob was kept")
	}
}

func TestGCKeepsBlobsYoungerThanTheGracePeriod(t *testing.T) {
	store := &Store{Dir: t.TempDir()}
	fresh, _ := store.Put([]byte("fresh"))
	gc := newGC(t, store)
	gc.Now = time.Now

	if err := gc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !store.Has(fresh) {
		t.Error("a blob stored within the grace period was deleted")
	}
}

func TestGCDeletesRepositoryCachesNoTestUses(t *testing.T) {
	used := "https://example.test/a.git"
	store := &Store{Dir: t.TempDir()}
	gc := newGC(t, store, gitTestWithHistory(testName, used))
	for _, url := range []string{used, "https://example.test/gone.git"} {
		if err := os.MkdirAll(filepath.Join(gc.RepoDir, git.RepoKey(url)+".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if err := gc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(gc.RepoDir)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 1 || !strings.HasPrefix(names[0], git.RepoKey(used)) {
		t.Errorf("repos left = %v, want only the cache for %s", names, used)
	}
}
