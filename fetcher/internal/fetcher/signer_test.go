package fetcher

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

func TestSignerURL(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	signer := &Signer{Key: key, BaseURL: "http://downlink-fetcher.downlink.svc:8080"}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("team-a/probe/3f2a"))
	token := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	want := "http://downlink-fetcher.downlink.svc:8080/v1/artifacts/team-a/probe/3f2a.tar.gz?token=" + token
	if got := signer.URL(testNamespace, testName, "3f2a"); got != want {
		t.Errorf("URL() = %q, want %q", got, want)
	}
}

func TestSignerVerify(t *testing.T) {
	signer := &Signer{Key: []byte("0123456789abcdef0123456789abcdef"), BaseURL: "http://f"}
	token := signer.Token(testNamespace, testName, testRevision)
	cases := []struct {
		name                 string
		ns, test, rev, token string
		want                 bool
	}{
		{"exact triple", testNamespace, testName, testRevision, token, true},
		{"other namespace", "team-b", testName, testRevision, token, false},
		{"other test", testNamespace, "other", testRevision, token, false},
		{"other revision", testNamespace, testName, "rev2", token, false},
		{"empty token", testNamespace, testName, testRevision, "", false},
		{"truncated token", testNamespace, testName, testRevision, token[:len(token)-2], false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := signer.Verify(tc.ns, tc.test, tc.rev, tc.token); got != tc.want {
				t.Errorf("Verify() = %v, want %v", got, tc.want)
			}
		})
	}
}
