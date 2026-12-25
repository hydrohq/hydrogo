package pack

import (
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/workflows"
)

func TestCuratedStarterPacksValidateAndApply(t *testing.T) {
	packs := []string{"crm-core", "erp-lite"}
	for _, id := range packs {
		t.Run(id, func(t *testing.T) {
			packDir := filepath.Join("..", "..", "examples", "packs", id)
			manifest, files, err := ValidateDir(packDir)
			if err != nil {
				t.Fatalf("ValidateDir(%s): %v", id, err)
			}
			if manifest.ID != id {
				t.Fatalf("manifest.ID: want %s got %s", id, manifest.ID)
			}
			if len(files) == 0 {
				t.Fatalf("expected files in pack %s", id)
			}

			wfDir := filepath.Join(packDir, "workflows")
			defs, err := workflows.LoadDir(wfDir)
			if err != nil {
				t.Fatalf("workflows.LoadDir(%s): %v", id, err)
			}
			if len(defs) == 0 {
				t.Fatalf("expected at least one workflow in pack %s", id)
			}

			target := t.TempDir()
			report, err := Apply(packDir, target, ApplyOptions{})
			if err != nil {
				t.Fatalf("Apply(%s): %v", id, err)
			}
			if len(report.Applied) == 0 {
				t.Fatalf("expected applied files for pack %s", id)
			}
		})
	}
}
