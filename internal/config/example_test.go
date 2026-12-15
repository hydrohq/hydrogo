package config

import (
	"path/filepath"
	"testing"
)

func TestExampleConfigLoadsWithKnownFields(t *testing.T) {
	dsn := "file:example-test.db"
	cfg, err := Load(filepath.Join("..", "..", "config.example.yaml"), func(string) (string, bool) { return "", false }, Overrides{DatabaseDSN: &dsn})
	if err != nil {
		t.Fatalf("config.example.yaml rejected by KnownFields/Validate: %v", err)
	}
	if cfg.WorkflowsDir == "" || cfg.DashboardsDir == "" {
		t.Fatalf("expected workflows/dashboards dirs, got %q %q", cfg.WorkflowsDir, cfg.DashboardsDir)
	}
	if cfg.Print.TemplatesDir == "" {
		t.Fatal("expected print.templates_dir from example")
	}
}
