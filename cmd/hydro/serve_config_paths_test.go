package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
)

func writeConfigForPathsTest(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func chdirForPathsTest(t *testing.T, dir string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
}

func TestResolveConfigRelativePathsAgainstConfigDirectory(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	chdirForPathsTest(t, other)
	configPath := writeConfigForPathsTest(t, dir, `database:
  dsn: "data/app.db?_journal=WAL"
media:
  dir: "data/media"
content_types_dir: "content-types"
workflows_dir: "workflows"
dashboards_dir: "dashboards"
print:
  templates_dir: "print-templates"
backup:
  local_dir: "backups"
admin_extensions:
  manifest_dir: "extensions"
  trusted_keys_file: "keys.json"
`)

	cfg := &config.Config{
		Database:        config.Database{Dialect: database.SQLite, DSN: "data/app.db?_journal=WAL"},
		Media:           config.Media{Dir: "data/media"},
		ContentTypesDir: "content-types",
		WorkflowsDir:    "workflows",
		DashboardsDir:   "dashboards",
		Print:           config.PrintConfig{TemplatesDir: "print-templates"},
		Backup:          config.Backup{LocalDir: "backups"},
		AdminExtensions: config.AdminExtensions{ManifestDir: "extensions", TrustedKeysFile: "keys.json"},
	}
	resolveConfigRelativePaths(cfg, configPath, map[string]bool{})
	if want := filepath.Join(dir, "data", "app.db") + "?_journal=WAL"; cfg.Database.DSN != want {
		t.Fatalf("database.dsn = %q, want %q", cfg.Database.DSN, want)
	}
	for name, got := range map[string]string{
		"media.dir": cfg.Media.Dir, "content_types_dir": cfg.ContentTypesDir, "workflows_dir": cfg.WorkflowsDir,
		"dashboards_dir": cfg.DashboardsDir, "print.templates_dir": cfg.Print.TemplatesDir,
		"backup.local_dir": cfg.Backup.LocalDir, "admin_extensions.manifest_dir": cfg.AdminExtensions.ManifestDir,
		"admin_extensions.trusted_keys_file": cfg.AdminExtensions.TrustedKeysFile,
	} {
		if want := filepath.Join(dir, map[string]string{"media.dir": "data/media", "content_types_dir": "content-types", "workflows_dir": "workflows", "dashboards_dir": "dashboards", "print.templates_dir": "print-templates", "backup.local_dir": "backups", "admin_extensions.manifest_dir": "extensions", "admin_extensions.trusted_keys_file": "keys.json"}[name]); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}

	// Environment overrides keep the caller's working-directory semantics.
	t.Setenv("HYDRO_DATABASE_DSN", "/explicit/env.db")
	t.Setenv("HYDRO_MEDIA_DIR", "/explicit/media")
	cfg2 := &config.Config{Database: config.Database{Dialect: database.SQLite, DSN: "data/app.db"}, Media: config.Media{Dir: "data/media"}}
	resolveConfigRelativePaths(cfg2, configPath, map[string]bool{})
	if cfg2.Database.DSN != "data/app.db" || cfg2.Media.Dir != "data/media" {
		t.Fatalf("env-supplied paths were rewritten: %+v %+v", cfg2.Database, cfg2.Media)
	}
	// CLI flag overrides are left alone too.
	cfg3 := &config.Config{Database: config.Database{Dialect: database.SQLite, DSN: "flag.db"}}
	resolveConfigRelativePaths(cfg3, configPath, map[string]bool{"database-dsn": true})
	if cfg3.Database.DSN != "flag.db" {
		t.Fatalf("flag DSN was rewritten: %q", cfg3.Database.DSN)
	}
	// Memory DSN stays memory.
	cfg4 := &config.Config{Database: config.Database{Dialect: database.SQLite, DSN: ":memory:"}}
	resolveConfigRelativePaths(cfg4, configPath, map[string]bool{})
	if cfg4.Database.DSN != ":memory:" {
		t.Fatalf("memory DSN was rewritten: %q", cfg4.Database.DSN)
	}
}

func TestResolveConfigRelativePathsLeavesDefaultsAlone(t *testing.T) {
	dir := t.TempDir()
	chdirForPathsTest(t, t.TempDir())
	configPath := writeConfigForPathsTest(t, dir, "profile: compact\nmodules: [core]\n")
	cfg := &config.Config{
		Media:           config.Media{Dir: "data/media"},
		ContentTypesDir: "content-types",
		WorkflowsDir:    "workflows",
		DashboardsDir:   "dashboards",
		Backup:          config.Backup{LocalDir: "backups"},
		AdminExtensions: config.AdminExtensions{ManifestDir: "manifests", TrustedKeysFile: "keys.json"},
		SEO:             config.SEO{OGCacheDir: "cache/og", FontsDir: "fonts"},
		GeoIP:           config.GeoIP{DatabasePath: "geoip.mmdb"},
		License:         config.License{File: "hydro.lic"},
		Print:           config.PrintConfig{TemplatesDir: "templates"},
		AdminTheme:      config.AdminTheme{CustomCSS: "custom.css"},
		Storefront:      config.StorefrontConfig{External: config.ExternalStorefrontConfig{Dir: "web", StaticDir: "web/static", EnvFile: "web/.env"}},
	}
	resolveConfigRelativePaths(cfg, configPath, map[string]bool{})
	if cfg.Media.Dir != "data/media" || cfg.ContentTypesDir != "content-types" || cfg.WorkflowsDir != "workflows" || cfg.DashboardsDir != "dashboards" {
		t.Fatalf("default paths were rebased onto config dir: media=%q content=%q workflows=%q dashboards=%q", cfg.Media.Dir, cfg.ContentTypesDir, cfg.WorkflowsDir, cfg.DashboardsDir)
	}
	if cfg.Backup.LocalDir != "backups" || cfg.AdminExtensions.ManifestDir != "manifests" || cfg.AdminExtensions.TrustedKeysFile != "keys.json" || cfg.SEO.OGCacheDir != "cache/og" || cfg.SEO.FontsDir != "fonts" || cfg.GeoIP.DatabasePath != "geoip.mmdb" || cfg.License.File != "hydro.lic" || cfg.Print.TemplatesDir != "templates" || cfg.AdminTheme.CustomCSS != "custom.css" || cfg.Storefront.External.Dir != "web" || cfg.Storefront.External.StaticDir != "web/static" || cfg.Storefront.External.EnvFile != "web/.env" {
		t.Fatalf("paths not written in YAML were rewritten: %+v", cfg)
	}
}

func TestResolveConfigRelativePathsKeepsEnvSuppliedPathsRelativeToCWD(t *testing.T) {
	dir := t.TempDir()
	chdirForPathsTest(t, t.TempDir())
	configPath := writeConfigForPathsTest(t, dir, `media:
  dir: "data/media"
backup:
  local_dir: "backups"
admin_extensions:
  manifest_dir: "manifests"
  trusted_keys_file: "keys.json"
seo:
  og_cache_dir: "cache/og"
  fonts_dir: "fonts"
storefront:
  external:
    dir: "web"
    static_dir: "web/static"
    env_file: "web/.env"
print:
  templates_dir: "templates"
`)
	t.Setenv("HYDRO_MEDIA_DIR", "data/media")
	t.Setenv("HYDRO_BACKUP_DIR", "backups")
	t.Setenv("HYDRO_ADMIN_EXTENSION_MANIFEST_DIR", "manifests")
	t.Setenv("HYDRO_ADMIN_EXTENSION_TRUSTED_KEYS_FILE", "keys.json")
	t.Setenv("HYDRO_SEO_OG_CACHE_DIR", "cache/og")
	t.Setenv("HYDRO_SEO_FONTS_DIR", "fonts")
	t.Setenv("HYDRO_STOREFRONT_EXTERNAL_DIR", "web")
	t.Setenv("HYDRO_STOREFRONT_EXTERNAL_STATIC_DIR", "web/static")
	t.Setenv("HYDRO_STOREFRONT_EXTERNAL_ENV_FILE", "web/.env")
	cfg := &config.Config{
		Media:           config.Media{Dir: "data/media"},
		Backup:          config.Backup{LocalDir: "backups"},
		AdminExtensions: config.AdminExtensions{ManifestDir: "manifests", TrustedKeysFile: "keys.json"},
		SEO:             config.SEO{OGCacheDir: "cache/og", FontsDir: "fonts"},
		Storefront:      config.StorefrontConfig{External: config.ExternalStorefrontConfig{Dir: "web", StaticDir: "web/static", EnvFile: "web/.env"}},
		Print:           config.PrintConfig{TemplatesDir: "templates"},
	}
	resolveConfigRelativePaths(cfg, configPath, map[string]bool{})
	if cfg.Media.Dir != "data/media" || cfg.Backup.LocalDir != "backups" || cfg.AdminExtensions.ManifestDir != "manifests" || cfg.AdminExtensions.TrustedKeysFile != "keys.json" || cfg.SEO.OGCacheDir != "cache/og" || cfg.SEO.FontsDir != "fonts" || cfg.Storefront.External.Dir != "web" || cfg.Storefront.External.StaticDir != "web/static" || cfg.Storefront.External.EnvFile != "web/.env" {
		t.Fatalf("env-supplied paths were rebased onto config dir: %+v", cfg)
	}
	if want := filepath.Join(dir, "templates"); cfg.Print.TemplatesDir != want {
		t.Fatalf("YAML print.templates_dir = %q, want %q", cfg.Print.TemplatesDir, want)
	}
}
