package testgen

import (
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

func TestGenerateUIEmitsSpecsWithGuardsAndHelpText(t *testing.T) {
	defs := []contenttypes.Definition{
		{
			ID: "invoices",
			Fields: []contenttypes.Field{
				{ID: "title", Kind: "text", Help: "Invoice title help", Placeholder: "INV-001"},
			},
			Actions: []contenttypes.Action{
				{ID: "void", Scope: "record", Confirm: &collections.ConfirmPrompt{Enabled: true, RequireText: "VOID"}},
				{ID: "bulk_noop", Scope: "collection"},
			},
		},
	}
	files := GenerateUI(defs)
	if len(files) != 1 || files[0].Path != "ui/invoices.ui.spec.ts" {
		t.Fatalf("unexpected files: %+v", files)
	}
	for _, want := range []string{
		"/admin/content/invoices",
		"Invoice title help",
		"INV-001",
		"action void declares confirm gate",
		`require_text="VOID"`,
	} {
		if !strings.Contains(files[0].Content, want) {
			t.Fatalf("missing %q in generated UI spec:\n%s", want, files[0].Content)
		}
	}
	if strings.Contains(files[0].Content, "bulk_noop") {
		t.Fatal("collection-scope action without confirm should not emit confirm test")
	}
}
