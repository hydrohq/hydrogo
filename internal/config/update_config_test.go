package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateMirrorConfigAndValidation(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	body := `
database:
  dialect: sqlite
  dsn: data/hydro.db
update:
  manifest_url: file:///opt/hydro/mirror/hydro-update.json
  public_key: dGVzdC1wdWJsaWMta2V5
  allow_private_host: true
`
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath, nil, Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatalf("Load valid update mirror config failed: %v", err)
	}
	if cfg.Update.ManifestURL != "file:///opt/hydro/mirror/hydro-update.json" || !cfg.Update.AllowPrivateHost || cfg.Update.PublicKey == "" {
		t.Fatalf("unexpected update config: %+v", cfg.Update)
	}

	envCfg, err := Load("", func(k string) (string, bool) {
		switch k {
		case "HYDRO_DATABASE_DSN":
			return "data/hydro.db", true
		case "HYDRO_UPDATE_MANIFEST_URL":
			return "https://mirror.internal.example/hydro-update.json", true
		case "HYDRO_UPDATE_ALLOW_PRIVATE_HOST":
			return "true", true
		default:
			return "", false
		}
	}, Overrides{SkipDeliverySecrets: true})
	if err != nil || envCfg.Update.ManifestURL != "https://mirror.internal.example/hydro-update.json" || !envCfg.Update.AllowPrivateHost {
		t.Fatalf("unexpected update env override: %+v err=%v", envCfg.Update, err)
	}

	badCreds := Config{Profile: "compact", Security: Security{PasswordResetTTL: "1h", InvitationTTL: "24h"}, I18N: I18N{DefaultLocale: "en", Locales: []string{"en"}}, Commerce: Commerce{MaxLineQuantity: 10}, Update: UpdateConfig{ManifestURL: "https://user:pass@mirror.example/m.json"}}
	if err := badCreds.Validate(); err == nil {
		t.Fatal("expected embedded credentials in update.manifest_url to fail validation")
	}

	badScheme := Config{Profile: "compact", Security: Security{PasswordResetTTL: "1h", InvitationTTL: "24h"}, I18N: I18N{DefaultLocale: "en", Locales: []string{"en"}}, Commerce: Commerce{MaxLineQuantity: 10}, Update: UpdateConfig{ManifestURL: "ftp://mirror.example/m.json"}}
	if err := badScheme.Validate(); err == nil {
		t.Fatal("expected unsupported update.manifest_url scheme to fail validation")
	}
}
