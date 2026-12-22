package fetcher

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorePutOpenHasDelete(t *testing.T) {
	store := &Store{Dir: t.TempDir()}
	data := []byte("archive bytes")
	digest, err := store.Put(data)
	if err != nil {
		t.Fatal(err)
	}
	hex := strings.TrimPrefix(digest, "sha256:")
	if _, err := os.Stat(filepath.Join(store.Dir, "blobs", "sha256", hex+".tar.gz")); err != nil {
		t.Fatalf("blob not stored at blobs/sha256/<hex>.tar.gz: %v", err)
	}
	if !store.Has(digest) {
		t.Error("Has() = false after Put")
	}
	f, size, err := store.Open(digest)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	_ = f.Close()
	if string(got) != string(data) || size != int64(len(data)) {
		t.Errorf("Open() = %q (%d bytes), want %q", got, size, data)
	}

	again, err := store.Put(data)
	if err != nil || again != digest {
		t.Errorf("second Put = %q, %v; want %q", again, err, digest)
	}
	entries, _ := os.ReadDir(filepath.Join(store.Dir, "blobs", "sha256"))
	if len(entries) != 1 {
		t.Errorf("store holds %d files after storing the same content twice, want 1", len(entries))
	}

	if err := store.Delete(digest); err != nil {
		t.Fatal(err)
	}
	if store.Has(digest) {
		t.Error("Has() = true after Delete")
	}
}
