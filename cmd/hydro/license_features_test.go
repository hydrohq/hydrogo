package main

import (
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
)

func TestHasLicenseFeature(t *testing.T) {
	devCfg := config.Config{License: config.License{Required: false}}
	if !hasLicenseFeature(devCfg, "enterprise_sso") {
		t.Fatal("expected dev config (Required=false) to permit feature")
	}
	if hasLicenseFeature(devCfg, "   ") {
		t.Fatal("expected blank feature name to return false")
	}

	prodCfg := config.Config{
		License: config.License{
			Required: true,
			Features: []string{" Regional_TR ", "enterprise_sso"},
		},
	}
	if !hasLicenseFeature(prodCfg, "enterprise_sso") {
		t.Fatal("expected enterprise_sso to be permitted")
	}
	if !hasLicenseFeature(prodCfg, "REGIONAL_TR") {
		t.Fatal("expected case-insensitive and whitespace-trimmed feature match")
	}
	if hasLicenseFeature(prodCfg, "enterprise_commerce_global") {
		t.Fatal("expected unlisted feature to fail closed when Required=true")
	}

	wildcardCfg := config.Config{
		License: config.License{
			Required: true,
			Features: []string{"*"},
		},
	}
	if !hasLicenseFeature(wildcardCfg, "enterprise_commerce_global") {
		t.Fatal("expected wildcard feature to permit any feature")
	}
}
