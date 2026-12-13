package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSearchConfigValidationAndEnv(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("http:\n  address: 127.0.0.1:8080\ndatabase:\n  dialect: sqlite\n  dsn: \""+filepath.ToSlash(filepath.Join(dir, "test.sqlite"))+"\"\nsearch:\n  driver: sql\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"HYDRO_SEARCH_DRIVER":  "meilisearch",
		"HYDRO_SEARCH_URL":     "https://search.example.com",
		"HYDRO_SEARCH_API_KEY": "secret-key",
		"HYDRO_SEARCH_INDEX":   "catalog_prod",
	}
	cfg, err := Load(cfgPath, func(k string) (string, bool) { v, ok := env[k]; return v, ok }, Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatalf("expected valid meilisearch config, got %v", err)
	}
	if cfg.Search.Driver != "meilisearch" || cfg.Search.URL != "https://search.example.com" || cfg.Search.Index != "catalog_prod" {
		t.Fatalf("unexpected search config: %+v", cfg.Search)
	}

	if err := (Config{Profile: "compact", Security: Security{PasswordResetTTL: "1h", InvitationTTL: "24h"}, I18N: I18N{DefaultLocale: "tr", Locales: []string{"tr"}}, Commerce: Commerce{MaxLineQuantity: 10}, Search: Search{Driver: "unknown"}}).Validate(); err == nil {
		t.Fatal("expected invalid search.driver to fail validation")
	}
	if err := (Config{Profile: "compact", Security: Security{PasswordResetTTL: "1h", InvitationTTL: "24h"}, I18N: I18N{DefaultLocale: "tr", Locales: []string{"tr"}}, Commerce: Commerce{MaxLineQuantity: 10}, Search: Search{Driver: "meilisearch"}}).Validate(); err == nil {
		t.Fatal("expected missing search.url for meilisearch to fail validation")
	}
	if err := validateSearchConfig(Search{
		Driver:   "sql",
		Synonyms: []SearchSynonym{{Synonyms: []string{"only_one"}}},
	}); err == nil {
		t.Fatal("expected single-entry search.synonyms equivalence group to fail validation")
	}
	if err := validateSearchConfig(Search{
		Driver: "sql",
		Synonyms: []SearchSynonym{
			{Synonyms: []string{"couch", "sofa"}},
			{Locale: "tr", Term: "koltuk", Synonyms: []string{"kanepe"}},
		},
	}); err != nil {
		t.Fatalf("expected valid search.synonyms config to pass, got %v", err)
	}
}
