package fetcher

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Store keeps prepared archives on disk, addressed by their sha256 digest.
type Store struct {
	Dir string
}

func (s *Store) blobDir() string { return filepath.Join(s.Dir, "blobs", "sha256") }

func (s *Store) blobPath(digest string) (string, bool) {
	hexDigest, ok := strings.CutPrefix(digest, "sha256:")
	if !ok || len(hexDigest) != sha256.Size*2 {
		return "", false
	}
	if _, err := hex.DecodeString(hexDigest); err != nil {
		return "", false
	}
	return filepath.Join(s.blobDir(), hexDigest+".tar.gz"), true
}

// Put stores data and returns its digest. Storing the same content twice keeps one copy.
func (s *Store) Put(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	path, _ := s.blobPath(digest)
	if s.Has(digest) {
		return digest, nil
	}
	if err := os.MkdirAll(s.blobDir(), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(s.blobDir(), ".put-*")
	if err != nil {
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return digest, nil
}

// Has reports whether the archive with digest is stored.
func (s *Store) Has(digest string) bool {
	path, ok := s.blobPath(digest)
	if !ok {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// Open returns the archive with digest and its size.
func (s *Store) Open(digest string) (io.ReadSeekCloser, int64, error) {
	path, ok := s.blobPath(digest)
	if !ok {
		return nil, 0, fs.ErrNotExist
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// Delete removes the archive with digest. Deleting a missing archive is not an error.
func (s *Store) Delete(digest string) error {
	path, ok := s.blobPath(digest)
	if !ok {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Digests lists the digests of all stored archives.
func (s *Store) Digests() ([]string, error) {
	entries, err := os.ReadDir(s.blobDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var digests []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".tar.gz"); ok {
			digests = append(digests, "sha256:"+name)
		}
	}
	return digests, nil
}

// ModifiedWithin reports whether the archive with digest was written after since.
func (s *Store) ModifiedWithin(digest string, since time.Time) bool {
	path, ok := s.blobPath(digest)
	if !ok {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.ModTime().After(since)
}

// Size returns the total size of all stored archives.
func (s *Store) Size() (int64, error) {
	entries, err := os.ReadDir(s.blobDir())
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var total int64
	for _, e := range entries {
		if info, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".tar.gz") {
			total += info.Size()
		}
	}
	return total, nil
}
