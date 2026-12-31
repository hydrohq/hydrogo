package collections

import (
	"context"
	"errors"
	"testing"
)

func taxInvoiceSchema() Schema {
	return Schema{
		ID:    "invoices",
		Label: "Invoices",
		Fields: []Field{
			{ID: "number", Label: "Number", Kind: Text, Required: true},
			{ID: "currency", Label: "Currency", Kind: Select, Options: []string{"TRY", "USD", "EUR"}, Required: true},
			{ID: "fx_rate", Label: "FX Rate", Kind: Number, Decimals: intPtr(4), Required: true},
			{ID: "net_sum", Label: "Net Sum", Kind: Number, Decimals: intPtr(2)},
			{ID: "tax_sum", Label: "Tax Sum", Kind: Number, Decimals: intPtr(2)},
			{ID: "withholding_sum", Label: "Withholding Sum", Kind: Number, Decimals: intPtr(2)},
			{ID: "grand_total", Label: "Grand Total", Kind: Number, Decimals: intPtr(2)},
			{ID: "base_total", Label: "Base Total", Kind: Number, Decimals: intPtr(2)},
			{ID: "status", Label: "Status", Kind: Select, Options: []string{"draft", "issued", "cancelled"}},
			{ID: "amended_from", Label: "Amended From", Kind: Relation, Relation: "invoices"},
			{
				ID:                     "lines",
				Label:                  "Lines",
				Kind:                   Lines,
				QuantityField:          "quantity",
				UnitPriceField:         "unit_price",
				DiscountPctField:       "discount_pct",
				TaxRateField:           "tax_rate",
				WithholdingRateField:   "withholding_rate",
				NetTotalField:          "net_total",
				TaxTotalField:          "tax_total",
				TotalField:             "line_total",
				NetRollupField:         "net_sum",
				TaxRollupField:         "tax_sum",
				WithholdingRollupField: "withholding_sum",
				RollupField:            "grand_total",
				Fields: []Field{
					{ID: "description", Label: "Description", Kind: Text, Required: true},
					{ID: "quantity", Label: "Qty", Kind: Number, Decimals: intPtr(2), Required: true},
					{ID: "unit_price", Label: "Unit Price", Kind: Number, Decimals: intPtr(2), Required: true},
					{ID: "discount_pct", Label: "Discount %", Kind: Number, Decimals: intPtr(2)},
					{ID: "tax_rate", Label: "VAT %", Kind: Number, Decimals: intPtr(2)},
					{ID: "withholding_rate", Label: "Withholding %", Kind: Number, Decimals: intPtr(2)},
					{ID: "net_total", Label: "Net Total", Kind: Number, Decimals: intPtr(2)},
					{ID: "tax_total", Label: "Tax Total", Kind: Number, Decimals: intPtr(2)},
					{ID: "line_total", Label: "Line Total", Kind: Number, Decimals: intPtr(2)},
				},
			},
		},
		States: &StateMachine{
			Field:   "status",
			Initial: "draft",
			Transitions: []Transition{
				{From: "draft", To: "issued"},
				{From: "issued", To: "cancelled"},
			},
			Amend: &AmendPolicy{
				CancelState: "cancelled",
				NumberField: "number",
			},
		},
		FXLock: &FXLockConfig{
			CurrencyField:   "currency",
			FXRateField:     "fx_rate",
			AmountField:     "grand_total",
			BaseAmountField: "base_total",
			LockStates:      []string{"issued"},
		},
	}
}

func TestLinesExactTaxDiscountWithholdingAndFXConversion(t *testing.T) {
	s := taxInvoiceSchema()
	if err := s.Validate(); err != nil {
		t.Fatalf("schema validate: %v", err)
	}

	// Mixed VAT rates (1%, 10%, 20%), line discount, tevkifat (50% of VAT),
	// client-supplied derived values ignored, and FX conversion computed with *big.Rat.
	clean, err := s.ValidateRecord(map[string]any{
		"number":      "INV-1",
		"currency":    "USD",
		"fx_rate":     35.125,
		"grand_total": 99999, // ignored
		"base_total":  88888, // ignored
		"lines": []any{
			map[string]any{"description": "Food", "quantity": 2, "unit_price": 100, "discount_pct": 10, "tax_rate": 1, "line_total": 1},
			map[string]any{"description": "Service", "quantity": 1, "unit_price": 200, "tax_rate": 10},
			map[string]any{"description": "Consulting", "quantity": 1, "unit_price": 1000, "tax_rate": 20, "withholding_rate": 50},
		},
	})
	if err != nil {
		t.Fatalf("ValidateRecord: %v", err)
	}

	// Row 1: 2*100=200, -10%=180.00 net, VAT 1%=1.80, total=181.80
	// Row 2: 1*200=200.00 net, VAT 10%=20.00, total=220.00
	// Row 3: 1*1000=1000.00 net, VAT 20%=200.00, withholding 50%=100.00, total=1100.00
	// Sums: net=1380.00, tax=221.80, withholding=100.00, grand_total=1501.80
	// FX: 1501.80 * 35.125 = 52750.725 -> half-up 2 decimals = 52750.73
	if clean["net_sum"] != 1380.0 {
		t.Fatalf("net_sum=%v, want 1380", clean["net_sum"])
	}
	if clean["tax_sum"] != 221.8 {
		t.Fatalf("tax_sum=%v, want 221.8", clean["tax_sum"])
	}
	if clean["withholding_sum"] != 100.0 {
		t.Fatalf("withholding_sum=%v, want 100", clean["withholding_sum"])
	}
	if clean["grand_total"] != 1501.8 {
		t.Fatalf("grand_total=%v, want 1501.8", clean["grand_total"])
	}
	if clean["base_total"] != 52750.73 {
		t.Fatalf("base_total=%v, want 52750.73", clean["base_total"])
	}

	rows := clean["lines"].([]any)
	r0 := rows[0].(map[string]any)
	if r0["net_total"] != 180.0 || r0["tax_total"] != 1.8 || r0["line_total"] != 181.8 {
		t.Fatalf("row0=%+v", r0)
	}
}

func TestLinesExactDecimalNoFloatDrift(t *testing.T) {
	s := Schema{
		ID:    "orders",
		Label: "Orders",
		Fields: []Field{
			{ID: "total", Label: "Total", Kind: Number, Decimals: intPtr(2)},
			{
				ID:             "items",
				Label:          "Items",
				Kind:           Lines,
				QuantityField:  "qty",
				UnitPriceField: "price",
				TotalField:     "line_total",
				RollupField:    "total",
				Fields: []Field{
					{ID: "qty", Label: "Qty", Kind: Number, Decimals: intPtr(2), Required: true},
					{ID: "price", Label: "Price", Kind: Number, Decimals: intPtr(2), Required: true},
					{ID: "line_total", Label: "Line Total", Kind: Number, Decimals: intPtr(2)},
				},
			},
		},
	}
	clean, err := s.ValidateRecord(map[string]any{
		"items": []any{
			map[string]any{"qty": 1, "price": 0.1},
			map[string]any{"qty": 1, "price": 0.2},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if clean["total"] != 0.3 {
		t.Fatalf("0.1+0.2=%v, want exact 0.3", clean["total"])
	}
}

func TestLinesValidationRejectsOutOfRangeRatesAndBadFX(t *testing.T) {
	s := taxInvoiceSchema()
	for _, tc := range []struct {
		name string
		data map[string]any
	}{
		{"discount above 100", map[string]any{"number": "1", "currency": "TRY", "fx_rate": 1, "lines": []any{map[string]any{"description": "x", "quantity": 1, "unit_price": 10, "discount_pct": 101}}}},
		{"negative tax", map[string]any{"number": "1", "currency": "TRY", "fx_rate": 1, "lines": []any{map[string]any{"description": "x", "quantity": 1, "unit_price": 10, "tax_rate": -1}}}},
		{"withholding above 100", map[string]any{"number": "1", "currency": "TRY", "fx_rate": 1, "lines": []any{map[string]any{"description": "x", "quantity": 1, "unit_price": 10, "withholding_rate": 120}}}},
		{"zero fx_rate", map[string]any{"number": "1", "currency": "USD", "fx_rate": 0, "lines": []any{}}},
		{"negative fx_rate", map[string]any{"number": "1", "currency": "USD", "fx_rate": -5, "lines": []any{}}},
	} {
		if _, err := s.ValidateRecord(tc.data); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func TestFXLockBlocksChangeInLockedStateAndUnlocksOnAmend(t *testing.T) {
	s := taxInvoiceSchema()
	repo := newAmendTestRepo(s)
	svc := Service{Repository: repo}
	ctx := context.Background()
	allow := func(string) bool { return true }

	created, err := svc.CreateRecord(ctx, "invoices", map[string]any{
		"number":   "INV-10",
		"currency": "USD",
		"fx_rate":  34.5,
		"lines": []any{
			map[string]any{"description": "Plan", "quantity": 1, "unit_price": 100, "tax_rate": 20},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Data["base_total"] != 4140.0 {
		t.Fatalf("base_total=%v, want 4140", created.Data["base_total"])
	}

	// Updating FX rate in draft state is allowed.
	draftUpd, err := svc.UpdateRecordVersion(ctx, "invoices", created.ID, map[string]any{
		"number":   "INV-10",
		"currency": "USD",
		"fx_rate":  35.0,
		"lines": []any{
			map[string]any{"description": "Plan", "quantity": 1, "unit_price": 100, "tax_rate": 20},
		},
	}, created.Version)
	if err != nil {
		t.Fatalf("draft update fx_rate: %v", err)
	}
	if draftUpd.Data["base_total"] != 4200.0 {
		t.Fatalf("updated base_total=%v, want 4200", draftUpd.Data["base_total"])
	}

	// Transition to locked "issued" state.
	issued, err := svc.Transition(ctx, "invoices", created.ID, "issued", draftUpd.Version, allow)
	if err != nil {
		t.Fatalf("transition issued: %v", err)
	}

	// Changing currency or fx_rate while issued must return ErrFXLocked.
	_, err = svc.UpdateRecordVersion(ctx, "invoices", issued.ID, map[string]any{
		"number":   "INV-10",
		"currency": "EUR",
		"fx_rate":  35.0,
		"lines": []any{
			map[string]any{"description": "Plan", "quantity": 1, "unit_price": 100, "tax_rate": 20},
		},
	}, issued.Version)
	if !errors.Is(err, ErrFXLocked) {
		t.Fatalf("expected ErrFXLocked on currency change, got %v", err)
	}
	_, err = svc.UpdateRecordVersion(ctx, "invoices", issued.ID, map[string]any{
		"number":   "INV-10",
		"currency": "USD",
		"fx_rate":  36.0,
		"lines": []any{
			map[string]any{"description": "Plan", "quantity": 1, "unit_price": 100, "tax_rate": 20},
		},
	}, issued.Version)
	if !errors.Is(err, ErrFXLocked) {
		t.Fatalf("expected ErrFXLocked on fx_rate change, got %v", err)
	}

	// Amending creates a new draft revision where FX can be changed freely.
	amended, err := svc.Amend(ctx, "invoices", issued.ID, issued.Version, allow)
	if err != nil {
		t.Fatalf("amend: %v", err)
	}
	revUpd, err := svc.UpdateRecordVersion(ctx, "invoices", amended.Amended.ID, map[string]any{
		"number":   amended.Amended.Data["number"],
		"currency": "EUR",
		"fx_rate":  38.0,
		"lines": []any{
			map[string]any{"description": "Plan", "quantity": 1, "unit_price": 100, "tax_rate": 20},
		},
	}, amended.Amended.Version)
	if err != nil {
		t.Fatalf("amended draft FX update failed: %v", err)
	}
	if revUpd.Data["base_total"] != 4560.0 {
		t.Fatalf("amended base_total=%v, want 4560", revUpd.Data["base_total"])
	}
}
