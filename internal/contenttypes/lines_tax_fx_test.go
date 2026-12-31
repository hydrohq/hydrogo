package contenttypes

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLinesTaxDiscountWithholdingAndFXLockYAML(t *testing.T) {
	dir := t.TempDir()
	yamlDoc := `id: invoices
label: Invoices
fx_lock:
  currency_field: currency
  fx_rate_field: fx_rate
  amount_field: grand_total
  base_amount_field: base_total
  lock_states: [issued]
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: issued}
fields:
  - {id: currency, label: Currency, kind: select, options: [TRY, USD, EUR], required: true}
  - {id: fx_rate, label: FX Rate, kind: number, decimals: 4, required: true}
  - {id: status, label: Status, kind: select, options: [draft, issued]}
  - {id: net_sum, label: Net Sum, kind: number, decimals: 2}
  - {id: tax_sum, label: Tax Sum, kind: number, decimals: 2}
  - {id: withholding_sum, label: Withholding Sum, kind: number, decimals: 2}
  - {id: grand_total, label: Grand Total, kind: number, decimals: 2}
  - {id: base_total, label: Base Total, kind: number, decimals: 2}
  - id: lines
    label: Lines
    kind: lines
    quantity_field: quantity
    unit_price_field: unit_price
    discount_pct_field: discount_pct
    tax_rate_field: tax_rate
    withholding_rate_field: withholding_rate
    net_total_field: net_total
    tax_total_field: tax_total
    total_field: line_total
    net_rollup_field: net_sum
    tax_rollup_field: tax_sum
    withholding_rollup_field: withholding_sum
    rollup_field: grand_total
    fields:
      - {id: quantity, label: Qty, kind: number, decimals: 2, required: true}
      - {id: unit_price, label: Price, kind: number, decimals: 2, read_permission: inv.price.read}
      - {id: discount_pct, label: Discount %, kind: number, decimals: 2}
      - {id: tax_rate, label: VAT %, kind: number, decimals: 2}
      - {id: withholding_rate, label: Withholding %, kind: number, decimals: 2}
      - {id: net_total, label: Net, kind: number, decimals: 2}
      - {id: tax_total, label: Tax, kind: number, decimals: 2}
      - {id: line_total, label: Total, kind: number, decimals: 2}
`
	if err := os.WriteFile(filepath.Join(dir, "invoices.yaml"), []byte(yamlDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	defs, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	schemas, err := Schemas(defs)
	if err != nil {
		t.Fatalf("Schemas: %v", err)
	}
	if schemas[0].FXLock == nil || schemas[0].FXLock.BaseAmountField != "base_total" {
		t.Fatalf("FXLock not mapped: %+v", schemas[0].FXLock)
	}
	if !isBulkServerManagedField(defs[0], Field{ID: "tax_sum"}) || !isBulkServerManagedField(defs[0], Field{ID: "base_total"}) {
		t.Fatal("expected tax_sum and base_total to be server-managed")
	}

	// Derived tax/net/total cells and rollups must be hidden when unit_price is unreadable.
	api := AdminAPI{Can: func(_ *http.Request, _ string) bool { return false }}
	rec := map[string]any{
		"net_sum":         100.0,
		"tax_sum":         20.0,
		"withholding_sum": 10.0,
		"grand_total":     110.0,
		"lines": []any{
			map[string]any{"quantity": 1.0, "unit_price": 100.0, "net_total": 100.0, "tax_total": 20.0, "line_total": 110.0},
		},
	}
	r := httptest.NewRequest("GET", "/api/v1/admin/content/invoices/1", nil)
	api.filterLineCells(r, defs[0], rec)
	for _, hidden := range []string{"net_sum", "tax_sum", "withholding_sum", "grand_total"} {
		if _, exists := rec[hidden]; exists {
			t.Fatalf("expected rollup %q to be hidden", hidden)
		}
	}
	row := rec["lines"].([]any)[0].(map[string]any)
	for _, hidden := range []string{"unit_price", "net_total", "tax_total", "line_total"} {
		if _, exists := row[hidden]; exists {
			t.Fatalf("expected line cell %q to be hidden", hidden)
		}
	}
}
