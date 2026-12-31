package collections

import (
	"errors"
	"testing"
	"time"
)

func TestSequenceAndSchemaHelpersMax(t *testing.T) {
	now := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	q := Sequence{Prefix: "INV-{yyyy}-{mm}-", Pad: 5}
	if err := q.validate(); err != nil {
		t.Fatalf("validate valid sequence: %v", err)
	}
	scope := q.Scope(now)
	if scope != "INV-2026-04-" {
		t.Fatalf("Scope = %q", scope)
	}
	if got := q.Format(scope, 42); got != "INV-2026-04-00042" {
		t.Fatalf("Format = %q", got)
	}
	for _, bad := range []Sequence{
		{Prefix: "BAD-{unknown}-", Pad: 3},
		{Prefix: "OK-", Pad: -1},
		{Prefix: "OK-", Pad: 13},
		{Prefix: "HAS SPACE", Pad: 2},
	} {
		if err := bad.validate(); !errors.Is(err, ErrInvalidSchema) {
			t.Fatalf("expected ErrInvalidSchema for %+v, got %v", bad, err)
		}
	}

	// ValidateFieldValue checks field value type/constraints.
	if err := ValidateFieldValue(Field{ID: "count", Label: "Count", Kind: Number}, "not-a-number"); err == nil {
		t.Fatal("expected invalid number error")
	}
	if err := ValidateFieldValue(Field{ID: "title", Label: "Title", Kind: Text, Required: true}, "Hello"); err != nil {
		t.Fatalf("expected valid text field, got %v", err)
	}
	schema := Schema{
		ID:     "notes",
		Label:  "Notes",
		Fields: []Field{{ID: "code", Label: "Code", Kind: Text, Sequence: &Sequence{Prefix: "N-", Pad: 3}}},
	}
	if len(schema.sequenceFields()) != 1 {
		t.Fatal("expected 1 sequence field")
	}
}
