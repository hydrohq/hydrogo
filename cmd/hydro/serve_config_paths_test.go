package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
)

func TestResolveConfigRelativePathsAgainstConfigDirectory(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(other); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	cfg := &config.Config{
		Database:        config.Database{Dialect: database.SQLite, DSN: "data/app.db?_journal=WAL"},
		Media:           config.Media{Dir: "data/media"},
		ContentTypesDir: "content-types",
		WorkflowsDir:    "workflows",
		DashboardsDir:   "dashboards",
		Print:           config.PrintConfig{TemplatesDir: "print-templates"},
	}
	resolveConfigRelativePaths(cfg, filepath.Join(dir, "config.yaml"), map[string]bool{})
	if want := filepath.Join(dir, "data", "app.db") + "?_journal=WAL"; cfg.Database.DSN != want {
		t.Fatalf("database.dsn = %q, want %q", cfg.Database.DSN, want)
	}
	for name, got := range map[string]string{
		"media.dir": cfg.Media.Dir, "content_types_dir": cfg.ContentTypesDir, "workflows_dir": cfg.WorkflowsDir,
		"dashboards_dir": cfg.DashboardsDir, "print.templates_dir": cfg.Print.TemplatesDir,
	} {
		if want := filepath.Join(dir, map[string]string{"media.dir": "data/media", "content_types_dir": "content-types", "workflows_dir": "workflows", "dashboards_dir": "dashboards", "print.templates_dir": "print-templates"}[name]); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}

	// Environment overrides keep the caller's working-directory semantics.
	t.Setenv("HYDRO_DATABASE_DSN", "/explicit/env.db")
	t.Setenv("HYDRO_MEDIA_DIR", "/explicit/media")
	cfg2 := &config.Config{Database: config.Database{Dialect: database.SQLite, DSN: "data/app.db"}, Media: config.Media{Dir: "data/media"}}
	resolveConfigRelativePaths(cfg2, filepath.Join(dir, "config.yaml"), map[string]bool{})
	if cfg2.Database.DSN != "data/app.db" || cfg2.Media.Dir != "data/media" {
		t.Fatalf("env-supplied paths were rewritten: %+v %+v", cfg2.Database, cfg2.Media)
	}
	_ = os.Unsetenv("HYDRO_DATABASE_DSN")
	_ = os.Unsetenv("HYDRO_MEDIA_DIR")
	// CLI flag overrides are left alone too.
	cfg3 := &config.Config{Database: config.Database{Dialect: database.SQLite, DSN: "flag.db"}}
	resolveConfigRelativePaths(cfg3, filepath.Join(dir, "config.yaml"), map[string]bool{"database-dsn": true})
	if cfg3.Database.DSN != "flag.db" {
		t.Fatalf("flag DSN was rewritten: %q", cfg3.Database.DSN)
	}
	// Memory DSN stays memory.
	cfg4 := &config.Config{Database: config.Database{Dialect: database.SQLite, DSN: ":memory:"}}
	resolveConfigRelativePaths(cfg4, filepath.Join(dir, "config.yaml"), map[string]bool{})
	if cfg4.Database.DSN != ":memory:" {
		t.Fatalf("memory DSN was rewritten: %q", cfg4.Database.DSN)
	}
}
