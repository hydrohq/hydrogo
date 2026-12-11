package blueprints

import (
	"testing"
)

func TestBoutiqueDefinitions(t *testing.T) {
	defs := BoutiqueDefinitions()
	if len(defs) != 6 {
		t.Fatalf("expected 6 boutique definitions, got %d", len(defs))
	}

	found := map[string]bool{}
	for _, d := range defs {
		found[d.ID] = true
	}

	for _, id := range []string{"store_settings", "products", "orders", "categories", "variants", "product_images"} {
		if !found[id] {
			t.Errorf("missing boutique definition %q", id)
		}
	}
}
