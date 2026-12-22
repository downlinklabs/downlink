package fetcher

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
)

// Signer issues and checks download tokens scoped to one SyntheticTest and revision.
type Signer struct {
	Key     []byte
	BaseURL string
}

func (s *Signer) mac(namespace, name, revision string) []byte {
	mac := hmac.New(sha256.New, s.Key)
	mac.Write([]byte(namespace + "/" + name + "/" + revision))
	return mac.Sum(nil)
}

// Token returns the download token for one SyntheticTest revision.
func (s *Signer) Token(namespace, name, revision string) string {
	return base64.RawURLEncoding.EncodeToString(s.mac(namespace, name, revision))
}

// URL returns the signed download URL for one SyntheticTest revision.
func (s *Signer) URL(namespace, name, revision string) string {
	return fmt.Sprintf("%s/v1/artifacts/%s/%s/%s.tar.gz?token=%s", s.BaseURL,
		url.PathEscape(namespace), url.PathEscape(name), url.PathEscape(revision), s.Token(namespace, name, revision))
}

// Verify reports whether token was issued for exactly this SyntheticTest revision.
func (s *Signer) Verify(namespace, name, revision, token string) bool {
	got, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return false
	}
	return hmac.Equal(got, s.mac(namespace, name, revision))
}
