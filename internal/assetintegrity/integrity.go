// Package assetintegrity verifies the SHA-256 digest of an Admin extension
// asset against a configured Subresource Integrity value. It is the one place
// that understands both accepted spellings, so the config loader and the asset
// handler agree on what a valid hash looks like.
package assetintegrity

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// ErrMismatch reports that the served bytes do not match the configured hash.
var ErrMismatch = errors.New("asset integrity check failed: content hash does not match")

// Parse turns a configured value into a lowercase hex SHA-256 digest. Both
// "sha256:<hex>" and the browser's SRI form "sha256-<base64>" are accepted.
func Parse(value string) (string, error) {
	v := strings.TrimSpace(value)
	switch {
	case strings.HasPrefix(strings.ToLower(v), "sha256:"):
		digest := strings.ToLower(v[len("sha256:"):])
		if len(digest) != sha256.Size*2 {
			return "", fmt.Errorf("asset integrity hash %q must be 64 hexadecimal characters", value)
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return "", fmt.Errorf("asset integrity hash %q is not hexadecimal", value)
		}
		return digest, nil
	case strings.HasPrefix(strings.ToLower(v), "sha256-"):
		raw, err := base64.StdEncoding.DecodeString(v[len("sha256-"):])
		if err != nil || len(raw) != sha256.Size {
			return "", fmt.Errorf("asset integrity hash %q is not a base64 SHA-256 digest", value)
		}
		return hex.EncodeToString(raw), nil
	default:
		return "", fmt.Errorf("asset integrity hash %q must start with sha256: or sha256-", value)
	}
}

// Digest returns the lowercase hex SHA-256 of data.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Verify compares data against a configured hash and reports ErrMismatch on a
// difference. A hash that does not parse is a configuration error, not a
// mismatch, so an operator sees which value is wrong.
func Verify(configured string, data []byte) error {
	want, err := Parse(configured)
	if err != nil {
		return err
	}
	if got := Digest(data); got != want {
		return ErrMismatch
	}
	return nil
}
