package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResidencyConfigAndValidation(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	body := `
database:
  dialect: sqlite
  dsn: data/hydro.db
residency:
  country_code: tr
  region: tr-west-1
  datacenter: dc-ist-01
  node_id: node-a1
  storage_region: tr-west-1
  backup_region: eu-central-1
`
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath, nil, Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatalf("Load valid residency config failed: %v", err)
	}
	if cfg.Residency.CountryCode != "TR" || cfg.Residency.Region != "tr-west-1" || cfg.Residency.Datacenter != "dc-ist-01" || cfg.Residency.NodeID != "node-a1" || cfg.Residency.StorageRegion != "tr-west-1" || cfg.Residency.BackupRegion != "eu-central-1" {
		t.Fatalf("unexpected residency config: %+v", cfg.Residency)
	}

	envCfg, err := Load("", func(k string) (string, bool) {
		switch k {
		case "HYDRO_DATABASE_DSN":
			return "data/hydro.db", true
		case "HYDRO_RESIDENCY_COUNTRY_CODE":
			return "de", true
		case "HYDRO_RESIDENCY_REGION":
			return "eu-central-1", true
		case "HYDRO_RESIDENCY_DATACENTER":
			return "fra-02", true
		default:
			return "", false
		}
	}, Overrides{SkipDeliverySecrets: true})
	if err != nil || envCfg.Residency.CountryCode != "DE" || envCfg.Residency.Datacenter != "fra-02" {
		t.Fatalf("unexpected residency env override: %+v err=%v", envCfg.Residency, err)
	}

	badCountry := Config{Profile: "compact", Security: Security{PasswordResetTTL: "1h", InvitationTTL: "24h"}, I18N: I18N{DefaultLocale: "en", Locales: []string{"en"}}, Commerce: Commerce{MaxLineQuantity: 10}, Residency: ResidencyConfig{CountryCode: "TUR"}}
	if err := badCountry.Validate(); err == nil {
		t.Fatal("expected invalid country_code to fail validation")
	}

	badRegion := Config{Profile: "compact", Security: Security{PasswordResetTTL: "1h", InvitationTTL: "24h"}, I18N: I18N{DefaultLocale: "en", Locales: []string{"en"}}, Commerce: Commerce{MaxLineQuantity: 10}, Residency: ResidencyConfig{Region: "bad\nline"}}
	if err := badRegion.Validate(); err == nil {
		t.Fatal("expected control character in residency.region to fail validation")
	}
}
