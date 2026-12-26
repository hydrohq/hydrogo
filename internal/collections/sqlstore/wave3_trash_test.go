package sqlstore

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hydrohq/hydrogo/internal/collections"
)

func TestDeriveTrashLabelRuneSafeUTF8(t *testing.T) {
	schema := collections.Schema{
		ID:     "notes",
		Fields: []collections.Field{{ID: "title", Kind: collections.Text}},
	}
	longTitle := strings.Repeat("şğıöüç", 60)
	got := deriveTrashLabel(schema, map[string]any{"title": longTitle}, "fallback")
	if !utf8.ValidString(got) {
		t.Fatal("deriveTrashLabel produced invalid UTF-8")
	}
	if len([]rune(got)) != 200 {
		t.Fatalf("expected 200 runes, got %d", len([]rune(got)))
	}
}
