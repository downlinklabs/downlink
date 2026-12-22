package fetcher

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for path, content := range files {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readArchive(t *testing.T, data []byte) []*tar.Header {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var headers []*tar.Header
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return headers
		}
		if err != nil {
			t.Fatal(err)
		}
		headers = append(headers, h)
	}
}

func TestArchiveIsDeterministic(t *testing.T) {
	files := map[string]string{execFile: "b", passFile: "ok", "a/z.ts": "z"}
	mtime := time.Unix(1_700_000_000, 0)

	first, firstDigest, err := Archive(writeTree(t, files), mtime)
	if err != nil {
		t.Fatal(err)
	}
	second, secondDigest, err := Archive(writeTree(t, files), mtime)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) || firstDigest != secondDigest {
		t.Error("archiving identical trees gave different output")
	}
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(firstDigest) {
		t.Errorf("digest %q is not sha256:<hex>", firstDigest)
	}
}

func TestArchiveEntries(t *testing.T) {
	dir := writeTree(t, map[string]string{execFile: "b", passFile: "ok"})
	if err := os.Chmod(filepath.Join(dir, execFile), 0o755); err != nil {
		t.Fatal(err)
	}
	mtime := time.Unix(1_700_000_000, 0)
	data, _, err := Archive(dir, mtime)
	if err != nil {
		t.Fatal(err)
	}
	headers := readArchive(t, data)
	names := make([]string, 0, len(headers))
	for _, h := range headers {
		names = append(names, h.Name)
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			t.Errorf("%s has owner %d/%d %q/%q, want 0/0", h.Name, h.Uid, h.Gid, h.Uname, h.Gname)
		}
		if !h.ModTime.Equal(mtime) {
			t.Errorf("%s mtime = %v, want %v", h.Name, h.ModTime, mtime)
		}
		switch {
		case h.Typeflag == tar.TypeDir && h.Mode != 0o755:
			t.Errorf("dir %s mode = %o, want 755", h.Name, h.Mode)
		case h.Name == "tests/"+execFile && h.Mode != 0o755:
			t.Errorf("executable mode = %o, want 755", h.Mode)
		case h.Name == "tests/"+passFile && h.Mode != 0o644:
			t.Errorf("file mode = %o, want 644", h.Mode)
		}
	}
	want := []string{"tests/", "tests/" + "a/", "tests/" + passFile, "tests/" + execFile}
	if len(names) != len(want) {
		t.Fatalf("entries = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("entries = %v, want %v", names, want)
		}
	}
}

func TestArchiveWrapsASingleFileInTheTestsDirectory(t *testing.T) {
	data, _, err := Archive(writeTree(t, map[string]string{"only.spec.ts": "x"}), time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	headers := readArchive(t, data)
	if len(headers) != 2 || headers[0].Name != "tests/" || headers[1].Name != "tests/only.spec.ts" {
		names := make([]string, 0, len(headers))
		for _, h := range headers {
			names = append(names, h.Name)
		}
		t.Errorf("entries = %v, want [tests/ tests/only.spec.ts]", names)
	}
}
