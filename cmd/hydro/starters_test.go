package main

import (
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/pack"
)

func TestStartersConfigAndSchemas(t *testing.T) {
	t.Parallel()

	startersRoot := filepath.Join("..", "..", "examples", "starters")

	configStarters := []struct {
		name           string
		expectedSchema string
	}{
		{name: "commerce", expectedSchema: "campaigns"},
		{name: "content-search", expectedSchema: "articles"},
	}

	for _, tc := range configStarters {
		dir := filepath.Join(startersRoot, tc.name)
		cfg, err := config.Load(filepath.Join(dir, "config.yaml"), nil, config.Overrides{SkipDeliverySecrets: true})
		if err != nil {
			t.Fatalf("%s config.Load failed: %v", tc.name, err)
		}
		defs, err := contenttypes.LoadDir(filepath.Join(dir, cfg.ContentTypesDir))
		if err != nil {
			t.Fatalf("%s contenttypes.LoadDir failed: %v", tc.name, err)
		}
		var found bool
		for _, def := range defs {
			if def.ID == tc.expectedSchema {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s expected schema %q not loaded", tc.name, tc.expectedSchema)
		}
	}

	packDirs := []string{
		filepath.Join("..", "..", "examples", "starter-minimal"),
		filepath.Join(startersRoot, "plugin-template"),
	}
	for _, dir := range packDirs {
		manifest, files, err := pack.ValidateDir(dir)
		if err != nil {
			t.Fatalf("pack.ValidateDir(%s) failed: %v", dir, err)
		}
		if manifest.ID == "" || len(files) == 0 {
			t.Fatalf("pack.ValidateDir(%s) returned empty manifest or content files: %+v %v", dir, manifest, files)
		}
	}
}
