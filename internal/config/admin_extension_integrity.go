package config

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/hydrohq/hydrogo/internal/assetintegrity"
)

// AdminExtensionIntegrity configures optional SHA-256 (Subresource Integrity)
// verification for the ES modules an extension serves under /admin/ext/<id>/.
// It is off by default: an extension that ships without a pinned hash keeps
// loading exactly as it did before this setting existed.
type AdminExtensionIntegrity struct {
	// Enabled turns verification on for every listed asset.
	Enabled bool `yaml:"enabled" json:"enabled,omitempty"`
	// Strict rejects an asset that has no configured hash instead of serving
	// it unchecked. Use it once every file of an extension is pinned.
	Strict bool `yaml:"strict" json:"strict,omitempty"`
	// Hashes maps "<extension id>/<file path>" to "sha256:<hex>" or the
	// browser's SRI spelling "sha256-<base64>".
	Hashes map[string]string `yaml:"hashes" json:"hashes,omitempty"`
}

// Lookup returns the configured hash for one asset and whether one exists.
func (a AdminExtensionIntegrity) Lookup(extID, file string) (string, bool) {
	if len(a.Hashes) == 0 {
		return "", false
	}
	key := path.Clean(strings.TrimPrefix("/"+strings.TrimSpace(extID)+"/"+strings.TrimSpace(file), "/"))
	value, ok := a.Hashes[key]
	return value, ok
}

// Rejects reports whether an asset with no configured hash must be refused.
func (a AdminExtensionIntegrity) Rejects(has bool) bool {
	return a.Enabled && !has && a.Strict
}

func validateAdminExtensionIntegrity(a AdminExtensionIntegrity) error {
	if !a.Enabled {
		if len(a.Hashes) > 0 {
			return errors.New("admin_extension_integrity.hashes is set but enabled is false; hashes have no effect until verification is enabled")
		}
		return nil
	}
	if len(a.Hashes) == 0 {
		return errors.New("admin_extension_integrity.enabled requires at least one entry in hashes")
	}
	if len(a.Hashes) > 4096 {
		return errors.New("admin_extension_integrity.hashes allows at most 4096 entries")
	}
	for key, value := range a.Hashes {
		k := strings.TrimSpace(key)
		if k == "" || strings.ContainsAny(k, "\x00\r\n\\") {
			return fmt.Errorf("admin_extension_integrity.hashes key %q is invalid", key)
		}
		if strings.HasPrefix(k, "/") || hasPathTraversalSegment(k) {
			return fmt.Errorf("admin_extension_integrity.hashes key %q must be a relative <extension id>/<file path>", key)
		}
		if !strings.Contains(k, "/") {
			return fmt.Errorf("admin_extension_integrity.hashes key %q must name the extension id and file, like erp-suite/views/schedule.js", key)
		}
		if _, err := assetintegrity.Parse(value); err != nil {
			return fmt.Errorf("admin_extension_integrity.hashes[%q]: %w", key, err)
		}
	}
	return nil
}
