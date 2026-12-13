package assetintegrity

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestParseAcceptsBothSpellings(t *testing.T) {
	digest := Digest([]byte("console.log(1)"))
	b64 := base64Of(t, digest)
	for _, value := range []string{"sha256:" + digest, "SHA256:" + strings.ToUpper(digest), "sha256-" + b64} {
		got, err := Parse(value)
		if err != nil {
			t.Fatalf("Parse(%q) = %v", value, err)
		}
		if got != digest {
			t.Fatalf("Parse(%q) = %q, want %q", value, got, digest)
		}
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	for _, value := range []string{"", "sha256:", "sha256:xyz", "sha256:" + strings.Repeat("a", 63), "md5:abc", "sha256-!!!", "sha256-" + base64Of(t, "short")} {
		if _, err := Parse(value); err == nil {
			t.Fatalf("Parse(%q) accepted a malformed hash", value)
		}
	}
}

func TestVerify(t *testing.T) {
	body := []byte("export default { mount() {} }")
	if err := Verify("sha256:"+Digest(body), body); err != nil {
		t.Fatalf("matching hash rejected: %v", err)
	}
	err := Verify("sha256:"+Digest([]byte("other")), body)
	if !errors.Is(err, ErrMismatch) {
		t.Fatalf("tampered body error = %v, want ErrMismatch", err)
	}
	if err := Verify("nonsense", body); err == nil || errors.Is(err, ErrMismatch) {
		t.Fatalf("configuration error = %v, want a parse error", err)
	}
}

// base64Of turns a hex digest (or plain text, for the malformed case) into the
// base64 body the SRI spelling uses.
func base64Of(t *testing.T, value string) string {
	t.Helper()
	raw, err := hex.DecodeString(value)
	if err != nil || len(raw) != 32 {
		raw = []byte(value)
	}
	return base64.StdEncoding.EncodeToString(raw)
}
