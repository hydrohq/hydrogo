package config

import (
	"strings"
	"testing"
)

func TestSiteSettingPrecedencePinsFromFileThenEnv(t *testing.T) {
	body := "site_settings:\n  site.name: \"From File\"\n  site.title: \"Pinned Title\"\n"
	env := map[string]string{
		"HYDRO_DATABASE_DSN":  "file:test.sqlite",
		"HYDRO_SITE_SETTINGS": `{"site.name":"From Env","site.description":"Env Description"}`,
	}
	cfg, err := Load(writeConfig(t, body), lookup(env), Overrides{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	pins := cfg.SiteSettingPins()
	if pins["site.name"].Value != "From Env" || pins["site.name"].Source != SettingSourceEnv {
		t.Fatalf("env must win over config.yaml: %+v", pins["site.name"])
	}
	if pins["site.title"].Value != "Pinned Title" || pins["site.title"].Source != SettingSourceFile {
		t.Fatalf("file pin lost: %+v", pins["site.title"])
	}
	if pins["site.description"].Source != SettingSourceEnv {
		t.Fatalf("env-only pin lost: %+v", pins["site.description"])
	}

	// Database value is overridden by a pin, untouched otherwise.
	if value, source := cfg.ResolveSiteSetting("site.name", "From DB"); value != "From Env" || source != SettingSourceEnv {
		t.Fatalf("resolve pinned = %q %q", value, source)
	}
	if value, source := cfg.ResolveSiteSetting("seo.llms_excluded_paths", "From DB"); value != "From DB" || source != SettingSourceDB {
		t.Fatalf("resolve db = %q %q", value, source)
	}
	empty := Config{}
	if value, source := empty.ResolveSiteSetting("site.name", ""); value != "" || source != SettingSourceAppPack {
		t.Fatalf("resolve default = %q %q", value, source)
	}
}

func TestSiteSettingPinsRejectInvalidInput(t *testing.T) {
	valid := map[string]string{"HYDRO_DATABASE_DSN": "file:test.sqlite"}
	for name, env := range map[string]string{
		"not json":      `not-json`,
		"not an object": `["site.name"]`,
		"empty key":     `{"":"x"}`,
	} {
		t.Run(name, func(t *testing.T) {
			values := map[string]string{}
			for key, value := range valid {
				values[key] = value
			}
			values["HYDRO_SITE_SETTINGS"] = env
			if _, err := Load(writeConfig(t, ""), lookup(values), Overrides{}); err == nil {
				t.Fatal("invalid HYDRO_SITE_SETTINGS accepted")
			}
		})
	}
	if _, err := Load(writeConfig(t, "site_settings:\n  Admin.Name: x\n"), lookup(valid), Overrides{}); err == nil {
		t.Fatal("invalid config.yaml setting key accepted")
	}
	if _, err := Load(writeConfig(t, "site_settings:\n  site.name: \""+strings.Repeat("x", 4097)+"\"\n"), lookup(valid), Overrides{}); err == nil {
		t.Fatal("oversized pinned value accepted")
	}
}

func TestSiteSettingEnvAcceptsScalarValues(t *testing.T) {
	env := map[string]string{
		"HYDRO_DATABASE_DSN":  "file:test.sqlite",
		"HYDRO_SITE_SETTINGS": `{"commerce.shipping_flat_rate_cents":250,"storefront.popup_enabled":true,"site.name":"Scalar Store"}`,
	}
	cfg, err := Load(writeConfig(t, "{}\n"), lookup(env), Overrides{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	pins := cfg.SiteSettingPins()
	if pins["commerce.shipping_flat_rate_cents"].Value != "250" {
		t.Fatalf("number pin = %q, want 250", pins["commerce.shipping_flat_rate_cents"].Value)
	}
	if pins["storefront.popup_enabled"].Value != "true" {
		t.Fatalf("bool pin = %q, want true", pins["storefront.popup_enabled"].Value)
	}
	if pins["site.name"].Value != "Scalar Store" {
		t.Fatalf("string pin = %q", pins["site.name"].Value)
	}
}

func TestSiteSettingEnvRejectsNestedValues(t *testing.T) {
	env := map[string]string{
		"HYDRO_DATABASE_DSN":  "file:test.sqlite",
		"HYDRO_SITE_SETTINGS": `{"site.name":{"nested":true}}`,
	}
	if _, err := Load(writeConfig(t, "{}\n"), lookup(env), Overrides{}); err == nil {
		t.Fatal("nested HYDRO_SITE_SETTINGS value accepted")
	}
}
