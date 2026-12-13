package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecurityEgressAndAdminFenceConfig(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	yamlBody := `
database:
  dialect: sqlite
  dsn: data/hydro.db
security:
  node_id: node-01
  region: eu-central-1
  egress:
    mode: allowlist
    allowed_hosts:
      - api.example.com
      - "*.trusted.example"
  admin_allowed_cidrs:
    - 10.10.0.0/16
    - 2001:db8::1
  admin_allowed_countries:
    - tr
    - de
`
	if err := os.WriteFile(cfgPath, []byte(yamlBody), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath, nil, Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatalf("Load valid security fence config failed: %v", err)
	}
	if cfg.Security.Egress.Mode != "allowlist" || len(cfg.Security.Egress.AllowedHosts) != 2 {
		t.Fatalf("unexpected egress config: %+v", cfg.Security.Egress)
	}
	if cfg.Security.NodeID != "node-01" || cfg.Security.Region != "eu-central-1" {
		t.Fatalf("unexpected node/region: %+v", cfg.Security)
	}

	envLookup := func(k string) (string, bool) {
		switch k {
		case "HYDRO_DATABASE_DSN":
			return "data/hydro.db", true
		case "HYDRO_SECURITY_EGRESS_MODE":
			return "airgapped", true
		case "HYDRO_SECURITY_ADMIN_ALLOWED_CIDRS":
			return "192.168.10.0/24, 127.0.0.1", true
		case "HYDRO_SECURITY_ADMIN_ALLOWED_COUNTRIES":
			return "us,gb", true
		case "HYDRO_NODE_ID":
			return "node-02", true
		case "HYDRO_REGION":
			return "us-east-1", true
		default:
			return "", false
		}
	}
	envCfg, err := Load("", envLookup, Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatalf("Load env security fence config failed: %v", err)
	}
	if envCfg.Security.Egress.Mode != "airgapped" || len(envCfg.Security.AdminAllowedCIDRs) != 2 || len(envCfg.Security.AdminAllowedCountries) != 2 || envCfg.Security.NodeID != "node-02" || envCfg.Security.Region != "us-east-1" {
		t.Fatalf("unexpected env overrides: %+v", envCfg.Security)
	}

	badModes := []Security{
		{PasswordResetTTL: "1h", InvitationTTL: "24h", Egress: EgressConfig{Mode: "invalid"}},
		{PasswordResetTTL: "1h", InvitationTTL: "24h", Egress: EgressConfig{Mode: "allowlist"}},
		{PasswordResetTTL: "1h", InvitationTTL: "24h", Egress: EgressConfig{Mode: "allowlist", AllowedHosts: []string{"https://bad.example"}}},
		{PasswordResetTTL: "1h", InvitationTTL: "24h", AdminAllowedCIDRs: []string{"not-an-ip"}},
		{PasswordResetTTL: "1h", InvitationTTL: "24h", AdminAllowedCountries: []string{"TUR"}},
		{PasswordResetTTL: "1h", InvitationTTL: "24h", NodeID: "bad\nnode"},
	}
	for idx, sec := range badModes {
		err := (Config{Profile: "compact", Security: sec, I18N: I18N{DefaultLocale: "en", Locales: []string{"en"}}, Commerce: Commerce{MaxLineQuantity: 10}}).Validate()
		if err == nil {
			t.Fatalf("case %d: expected validation error for invalid security config %+v", idx, sec)
		}
	}
}
