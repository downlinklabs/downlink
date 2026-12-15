package builder

import (
	"regexp"
	"strings"
	"testing"
)

func TestInlineRevision(t *testing.T) {
	cases := []struct {
		name   string
		inline string
		want   string
	}{
		{"empty", "", "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"abc", "abc", "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := InlineRevision(tc.inline); got != tc.want {
				t.Errorf("InlineRevision(%q) = %q, want %q", tc.inline, got, tc.want)
			}
		})
	}
}

func TestInlineRevisionDoesNotNormalize(t *testing.T) {
	lf, crlf, bare := InlineRevision("a\n"), InlineRevision("a\r\n"), InlineRevision("a")
	if lf == crlf || lf == bare || crlf == bare {
		t.Errorf("expected distinct revisions, got %q %q %q", lf, crlf, bare)
	}
}

func TestInlineRevisionFormat(t *testing.T) {
	format := regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	for _, inline := range []string{"", "x", "import { test } from '@playwright/test';\n"} {
		if got := InlineRevision(inline); !format.MatchString(got) {
			t.Errorf("InlineRevision(%q) = %q does not match %s", inline, got, format)
		}
	}
}

func TestInlineSourceConfigMapName(t *testing.T) {
	if got, want := InlineSourceConfigMapName("checkout", "abc"), "checkout-source-ba7816bf8f"; got != want {
		t.Errorf("InlineSourceConfigMapName = %q, want %q", got, want)
	}
	if InlineSourceConfigMapName("checkout", "abc") == InlineSourceConfigMapName("checkout", "abd") {
		t.Error("expected different names for different inline content")
	}
}

func TestInlineSourceConfigMapNameFitsLongTestNames(t *testing.T) {
	longName := strings.Repeat("a", 250)
	got := InlineSourceConfigMapName(longName, "abc")
	if len(got) > 253 {
		t.Errorf("name is %d characters, want at most 253", len(got))
	}
	if !strings.HasSuffix(got, "-source-ba7816bf8f") {
		t.Errorf("name %q lost its content suffix", got)
	}
}
