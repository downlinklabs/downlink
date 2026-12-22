package redact

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxMessageBytes = 1024

var (
	urlPattern        = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)
	secretPairPattern = regexp.MustCompile(
		`(?i)([A-Za-z0-9_.-]*(?:token|secret|password|signature|credential)[A-Za-z0-9_.-]*)=[^\s&"',;]+`)
)

// Message removes URL credentials, query strings and secret-like key=value pairs, collapses whitespace,
// and truncates to MaxMessageBytes on a rune boundary.
func Message(message string) string {
	message = urlPattern.ReplaceAllStringFunc(message, URL)
	message = secretPairPattern.ReplaceAllString(message, "${1}=[REDACTED]")
	message = strings.Join(strings.Fields(message), " ")
	return truncateBytes(message, MaxMessageBytes)
}

// URL removes userinfo, the query string and the fragment from a URL.
func URL(url string) string {
	if i := strings.IndexAny(url, "?#"); i >= 0 {
		url = url[:i]
	}
	scheme, rest, _ := strings.Cut(url, "://")
	authority, path, hasPath := strings.Cut(rest, "/")
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}
	if hasPath {
		return scheme + "://" + authority + "/" + path
	}
	return scheme + "://" + authority
}

func truncateBytes(message string, limit int) string {
	if len(message) <= limit {
		return message
	}
	const ellipsis = "…"
	cut := limit - len(ellipsis)
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut] + ellipsis
}
