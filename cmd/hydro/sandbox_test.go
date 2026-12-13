package main

import (
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

func TestSandboxDeployConfigAndSchema(t *testing.T) {
	t.Parallel()

	sandboxDir := filepath.Join("..", "..", "deploy", "sandbox")
	cfg, err := config.Load(filepath.Join(sandboxDir, "config.yaml"), nil, config.Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatalf("sandbox config.Load failed: %v", err)
	}
	if !cfg.Sandbox.Enabled || !cfg.Sandbox.BlockDestructive || cfg.Sandbox.ResetIntervalMinutes != 15 {
		t.Fatalf("unexpected sandbox config: %+v", cfg.Sandbox)
	}
	if cfg.Security.Egress.Mode != "airgapped" {
		t.Fatalf("expected airgapped egress mode on sandbox config, got %q", cfg.Security.Egress.Mode)
	}

	defs, err := contenttypes.LoadDir(filepath.Join(sandboxDir, cfg.ContentTypesDir))
	if err != nil {
		t.Fatalf("sandbox contenttypes.LoadDir failed: %v", err)
	}
	if len(defs) != 1 || defs[0].ID != "projects" || defs[0].Views == nil || defs[0].Views.Kanban == nil {
		t.Fatalf("expected projects showcase schema with kanban view, got %+v", defs)
	}
}
