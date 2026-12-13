package config

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateAdminExtensionIntegrity(t *testing.T) {
	good := "sha256:" + strings.Repeat("a", 64)
	tests := []struct {
		name    string
		policy  AdminExtensionIntegrity
		wantErr string
	}{
		{"default off", AdminExtensionIntegrity{}, ""},
		{"hashes without enabled", AdminExtensionIntegrity{Hashes: map[string]string{"erp/a.js": good}}, "enabled is false"},
		{"enabled without hashes", AdminExtensionIntegrity{Enabled: true}, "at least one entry"},
		{"valid policy", AdminExtensionIntegrity{Enabled: true, Hashes: map[string]string{"erp/a.js": good}}, ""},
		{"sri spelling", AdminExtensionIntegrity{Enabled: true, Hashes: map[string]string{"erp/views/a.js": sriOf(t, strings.Repeat("a", 64))}}, ""},
		{"traversal key", AdminExtensionIntegrity{Enabled: true, Hashes: map[string]string{"../erp/a.js": good}}, "relative"},
		{"absolute key", AdminExtensionIntegrity{Enabled: true, Hashes: map[string]string{"/erp/a.js": good}}, "relative"},
		{"missing file part", AdminExtensionIntegrity{Enabled: true, Hashes: map[string]string{"erp": good}}, "extension id and file"},
		{"bad hash", AdminExtensionIntegrity{Enabled: true, Hashes: map[string]string{"erp/a.js": "sha256:zz"}}, "hash"},
		{"bad spelling", AdminExtensionIntegrity{Enabled: true, Hashes: map[string]string{"erp/a.js": "md5:abc"}}, "sha256"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAdminExtensionIntegrity(tc.policy)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestAdminExtensionIntegrityLookupAndStrict(t *testing.T) {
	policy := AdminExtensionIntegrity{
		Enabled: true,
		Strict:  true,
		Hashes:  map[string]string{"erp-suite/views/a.js": "sha256:" + strings.Repeat("a", 64)},
	}
	if _, ok := policy.Lookup("erp-suite", "/views/a.js"); !ok {
		t.Fatal("leading slash was not normalised")
	}
	if _, ok := policy.Lookup("erp-suite", "views/b.js"); ok {
		t.Fatal("unpinned file reported a hash")
	}
	if !policy.Rejects(false) {
		t.Fatal("strict policy must refuse an unpinned asset")
	}
	policy.Strict = false
	if policy.Rejects(false) {
		t.Fatal("lenient policy must serve an unpinned asset")
	}
	off := AdminExtensionIntegrity{Strict: true}
	if off.Rejects(false) {
		t.Fatal("a disabled policy must never refuse an asset")
	}
}

func TestAdminExtensionIntegrityParsesFromYAML(t *testing.T) {
	dir := t.TempDir()
	src := "profile: compact\nmodules: [core]\ndatabase:\n  dsn: \"./test.db\"\nadmin_extension_integrity:\n  enabled: true\n  strict: true\n  hashes:\n    erp-suite/views/schedule.js: \"sha256:" + strings.Repeat("b", 64) + "\"\n"
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, nil, Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !cfg.AdminExtensionIntegrity.Enabled || !cfg.AdminExtensionIntegrity.Strict {
		t.Fatalf("policy not loaded: %+v", cfg.AdminExtensionIntegrity)
	}
	if got, ok := cfg.AdminExtensionIntegrity.Lookup("erp-suite", "views/schedule.js"); !ok || !strings.HasPrefix(got, "sha256:b") {
		t.Fatalf("hash not loaded: %q %v", got, ok)
	}
}

// sriOf turns a hex digest into the browser's sha256-<base64> spelling.
func sriOf(t *testing.T, digest string) string {
	t.Helper()
	raw, err := hex.DecodeString(digest)
	if err != nil {
		t.Fatalf("digest %q: %v", digest, err)
	}
	return "sha256-" + base64.StdEncoding.EncodeToString(raw)
}
