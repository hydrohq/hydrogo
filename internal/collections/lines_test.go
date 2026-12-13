package collections

import (
	"encoding/json"
	"errors"
	"testing"
)

func lineSchema() Schema {
	min, max := 1, 3
	return Schema{ID: "invoices", Label: "Invoices", Fields: []Field{
		{ID: "number", Label: "Number", Kind: Text},
		{ID: "total", Label: "Total", Kind: Number, Decimals: intPtr(2)},
		{ID: "lines", Label: "Lines", Kind: Lines, MinRows: &min, MaxRows: &max,
			TotalField: "line_total", QuantityField: "quantity", UnitPriceField: "unit_price", RollupField: "total",
			Fields: []Field{
				{ID: "description", Label: "Description", Kind: Text, Required: true},
				{ID: "quantity", Label: "Quantity", Kind: Number},
				{ID: "unit_price", Label: "Unit Price", Kind: Number, Decimals: intPtr(2)},
				{ID: "line_total", Label: "Line Total", Kind: Number, Decimals: intPtr(2)},
			}},
	}}
}

func intPtr(value int) *int { return &value }

func TestLinesExactTotalsAndRollup(t *testing.T) {
	schema := lineSchema()
	if err := schema.Validate(); err != nil {
		t.Fatal(err)
	}
	clean, err := schema.ValidateRecord(map[string]any{
		"number": "INV-1",
		"lines": []any{
			map[string]any{"description": "Tenth", "quantity": 3.0, "unit_price": 0.1},
			map[string]any{"description": "Widget", "quantity": 2.0, "unit_price": 19.99, "line_total": 999.0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, ok := lineRows(clean["lines"])
	if !ok || len(rows) != 2 {
		t.Fatalf("lines=%v", clean["lines"])
	}
	if rows[0]["line_total"] != 0.3 {
		t.Fatalf("0.1*3 should be exactly 0.3, got %v", rows[0]["line_total"])
	}
	if rows[1]["line_total"] != 39.98 {
		t.Fatalf("19.99*2 should be 39.98, got %v (client value must be ignored)", rows[1]["line_total"])
	}
	if clean["total"] != 40.28 {
		t.Fatalf("rollup should be the exact sum 40.28, got %v", clean["total"])
	}
	// The rollup overrides whatever the client sent.
	clean, err = schema.ValidateRecord(map[string]any{
		"total": 1234.0,
		"lines": []any{map[string]any{"description": "Half", "quantity": 0.005, "unit_price": 1.0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, _ = lineRows(clean["lines"])
	if rows[0]["line_total"] != 0.01 || clean["total"] != 0.01 {
		t.Fatalf("round half away from zero expected 0.01, rows=%v total=%v", rows, clean["total"])
	}
}

func TestLinesRowBoundsAndCellValidation(t *testing.T) {
	schema := lineSchema()
	cases := map[string]any{
		"no rows":               []any{},
		"too many":              []any{map[string]any{"description": "a"}, map[string]any{"description": "b"}, map[string]any{"description": "c"}, map[string]any{"description": "d"}},
		"not an object":         []any{"row"},
		"unknown cell":          []any{map[string]any{"description": "a", "colour": "red"}},
		"missing required cell": []any{map[string]any{"quantity": 1.0}},
		"too many decimals":     []any{map[string]any{"description": "a", "unit_price": 1.234}},
	}
	for name, lines := range cases {
		if _, err := schema.ValidateRecord(map[string]any{"lines": lines}); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: error=%v", name, err)
		}
	}
	// A total that cannot be held exactly is refused rather than rounded.
	if _, err := schema.ValidateRecord(map[string]any{"lines": []any{map[string]any{"description": "Big", "quantity": 1e14, "unit_price": 1.0}}}); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("inexact total error=%v", err)
	}
	// The rollup field is server-computed and never required from a client.
	if _, err := schema.ValidateRecord(map[string]any{"lines": []any{map[string]any{"description": "Ok"}}}); err != nil {
		t.Fatalf("row without a total should save: %v", err)
	}
}

func TestLinesRollupCountsRowsWithoutTotalField(t *testing.T) {
	schema := Schema{ID: "checklists", Label: "Checklists", Fields: []Field{
		{ID: "items_total", Label: "Items", Kind: Number, Decimals: intPtr(0)},
		{ID: "items", Label: "Items", Kind: Lines, RollupField: "items_total", Fields: []Field{
			{ID: "label", Label: "Label", Kind: Text},
		}},
	}}
	if err := schema.Validate(); err != nil {
		t.Fatal(err)
	}
	clean, err := schema.ValidateRecord(map[string]any{"items": []any{map[string]any{"label": "one"}, map[string]any{"label": "two"}}})
	if err != nil {
		t.Fatal(err)
	}
	if clean["items_total"] != 2.0 {
		t.Fatalf("row count rollup=%v", clean["items_total"])
	}
}

func TestLinesSchemaValidationRules(t *testing.T) {
	invalid := map[string]func(Schema) Schema{
		"no nested fields": func(s Schema) Schema { s.Fields[2].Fields = nil; return s },
		"relation cell": func(s Schema) Schema {
			s.Fields[2].Fields = append(s.Fields[2].Fields, Field{ID: "owner", Label: "Owner", Kind: Relation, Relation: "users"})
			return s
		},
		"nested lines": func(s Schema) Schema {
			s.Fields[2].Fields = append(s.Fields[2].Fields, Field{ID: "deeper", Label: "Deeper", Kind: Lines, Fields: []Field{{ID: "a", Label: "A", Kind: Text}}})
			return s
		},
		"duplicate cell": func(s Schema) Schema { s.Fields[2].Fields[1].ID = "description"; return s },
		"max rows too high": func(s Schema) Schema {
			tooMany := 501
			s.Fields[2].MaxRows = &tooMany
			return s
		},
		"min above max":          func(s Schema) Schema { tooMany := 9; s.Fields[2].MinRows = &tooMany; return s },
		"total without quantity": func(s Schema) Schema { s.Fields[2].QuantityField = ""; return s },
		"total not a number":     func(s Schema) Schema { s.Fields[2].TotalField = "description"; return s },
		"total field required": func(s Schema) Schema {
			for i := range s.Fields[2].Fields {
				if s.Fields[2].Fields[i].ID == "line_total" {
					s.Fields[2].Fields[i].Required = true
				}
			}
			return s
		},
		"rollup to text field": func(s Schema) Schema { s.Fields[2].RollupField = "number"; return s },
		"rollup to unknown":    func(s Schema) Schema { s.Fields[2].RollupField = "missing"; return s },
		"unique lines field":   func(s Schema) Schema { s.Fields[2].Unique = true; return s },
		"localized lines":      func(s Schema) Schema { s.Fields[2].Localized = true; return s },
		"computed lines":       func(s Schema) Schema { s.Fields[2].Computed = "total"; return s },
	}
	for name, mutate := range invalid {
		if err := mutate(lineSchema()).Validate(); !errors.Is(err, ErrInvalidSchema) {
			t.Errorf("%s: error=%v", name, err)
		}
	}
}

func TestLinesStoredAsJSONNumbers(t *testing.T) {
	schema := lineSchema()
	clean, err := schema.ValidateRecord(map[string]any{"lines": []any{map[string]any{"description": "x", "quantity": 2.0, "unit_price": 19.99}}})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(clean)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	rows, ok := lineRows(decoded["lines"])
	if !ok || rows[0]["line_total"] != 39.98 {
		t.Fatalf("decoded lines=%v", decoded["lines"])
	}
}
