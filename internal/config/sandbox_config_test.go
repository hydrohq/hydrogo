package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSandboxConfigAndValidation(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	body := `
database:
  dialect: sqlite
  dsn: data/sandbox.db
sandbox:
  enabled: true
  reset_interval_minutes: 15
  banner_message: "Public Sandbox resets every 15 minutes."
  block_destructive: true
`
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath, nil, Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatalf("Load valid sandbox config failed: %v", err)
	}
	if !cfg.Sandbox.Enabled || cfg.Sandbox.ResetIntervalMinutes != 15 || !cfg.Sandbox.BlockDestructive {
		t.Fatalf("unexpected sandbox config: %+v", cfg.Sandbox)
	}

	envCfg, err := Load("", func(k string) (string, bool) {
		switch k {
		case "HYDRO_DATABASE_DSN":
			return "data/sandbox.db", true
		case "HYDRO_SANDBOX_ENABLED":
			return "true", true
		default:
			return "", false
		}
	}, Overrides{SkipDeliverySecrets: true})
	if err != nil || !envCfg.Sandbox.Enabled {
		t.Fatalf("expected HYDRO_SANDBOX_ENABLED=true to enable sandbox, got %+v err=%v", envCfg.Sandbox, err)
	}

	badInterval := Config{Profile: "compact", Security: Security{PasswordResetTTL: "1h", InvitationTTL: "24h"}, I18N: I18N{DefaultLocale: "en", Locales: []string{"en"}}, Commerce: Commerce{MaxLineQuantity: 10}, Sandbox: SandboxConfig{Enabled: true, ResetIntervalMinutes: 2}}
	if err := badInterval.Validate(); err == nil {
		t.Fatal("expected reset_interval_minutes=2 to fail validation")
	}

	badBanner := Config{Profile: "compact", Security: Security{PasswordResetTTL: "1h", InvitationTTL: "24h"}, I18N: I18N{DefaultLocale: "en", Locales: []string{"en"}}, Commerce: Commerce{MaxLineQuantity: 10}, Sandbox: SandboxConfig{Enabled: true, BannerMessage: "bad\nline"}}
	if err := badBanner.Validate(); err == nil {
		t.Fatal("expected control character in banner_message to fail validation")
	}
}
