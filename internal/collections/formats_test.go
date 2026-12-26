package collections

import (
	"errors"
	"testing"
)

func TestFieldFormatSchemaValidation(t *testing.T) {
	dec2 := 2
	valid := Schema{
		ID:    "leads",
		Label: "Leads",
		Fields: []Field{
			{ID: "email", Label: "Email", Kind: Text, Format: FormatEmail},
			{ID: "phone", Label: "Phone", Kind: Text, Format: FormatPhone},
			{ID: "website", Label: "Website", Kind: Text, Format: FormatURL},
			{ID: "currency_code", Label: "Currency", Kind: Select, Options: []string{"USD", "EUR", "TRY"}},
			{ID: "amount", Label: "Amount", Kind: Number, Format: FormatCurrency, Currency: "USD", CurrencyField: "currency_code", Decimals: &dec2},
			{ID: "win_prob", Label: "Win Prob", Kind: Number, Format: FormatPercent, Decimals: &dec2},
			{ID: "rating", Label: "Rating", Kind: Number, Format: FormatRating},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid schema, got %v", err)
	}

	invalidCases := []struct {
		name   string
		schema Schema
	}{
		{
			name: "email on number",
			schema: Schema{ID: "s", Label: "S", Fields: []Field{
				{ID: "x", Label: "X", Kind: Number, Format: FormatEmail},
			}},
		},
		{
			name: "currency without format",
			schema: Schema{ID: "s", Label: "S", Fields: []Field{
				{ID: "x", Label: "X", Kind: Number, Currency: "USD"},
			}},
		},
		{
			name: "lowercase currency code",
			schema: Schema{ID: "s", Label: "S", Fields: []Field{
				{ID: "x", Label: "X", Kind: Number, Format: FormatCurrency, Currency: "usd"},
			}},
		},
		{
			name: "currency_field missing",
			schema: Schema{ID: "s", Label: "S", Fields: []Field{
				{ID: "x", Label: "X", Kind: Number, Format: FormatCurrency, CurrencyField: "missing"},
			}},
		},
		{
			name: "currency_field wrong kind",
			schema: Schema{ID: "s", Label: "S", Fields: []Field{
				{ID: "n", Label: "N", Kind: Number},
				{ID: "x", Label: "X", Kind: Number, Format: FormatCurrency, CurrencyField: "n"},
			}},
		},
		{
			name: "unknown format",
			schema: Schema{ID: "s", Label: "S", Fields: []Field{
				{ID: "x", Label: "X", Kind: Text, Format: "iban"},
			}},
		},
		{
			name: "rating on text",
			schema: Schema{ID: "s", Label: "S", Fields: []Field{
				{ID: "x", Label: "X", Kind: Text, Format: FormatRating},
			}},
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.schema.Validate(); !errors.Is(err, ErrInvalidSchema) {
				t.Fatalf("expected ErrInvalidSchema, got %v", err)
			}
		})
	}
}

func TestFieldFormatRecordValidation(t *testing.T) {
	dec2 := 2
	s := Schema{
		ID:    "contacts",
		Label: "Contacts",
		Fields: []Field{
			{ID: "email", Label: "Email", Kind: Text, Format: FormatEmail},
			{ID: "phone", Label: "Phone", Kind: Text, Format: FormatPhone},
			{ID: "website", Label: "Website", Kind: Text, Format: FormatURL},
			{ID: "amount", Label: "Amount", Kind: Number, Format: FormatCurrency, Currency: "TRY", Decimals: &dec2},
			{ID: "margin", Label: "Margin", Kind: Number, Format: FormatPercent, Decimals: &dec2},
			{ID: "rating", Label: "Rating", Kind: Number, Format: FormatRating},
		},
	}

	okRec, err := s.ValidateRecord(map[string]any{
		"email":   "ada.lovelace@acme.example",
		"phone":   "+90 532 555 01 99",
		"website": "https://hydrogo.dev/docs",
		"amount":  1250.5,
		"margin":  18.25,
		"rating":  5,
	})
	if err != nil {
		t.Fatalf("expected valid record, got %v", err)
	}
	if okRec["email"] != "ada.lovelace@acme.example" {
		t.Fatalf("unexpected email: %v", okRec["email"])
	}

	badValues := []struct {
		field string
		val   any
	}{
		{"email", "not-an-email"},
		{"email", "a@b"},
		{"email", "a b@example.com"},
		{"phone", "123"},
		{"phone", "abc-def-ghij"},
		{"phone", "+1234567890123456789"},
		{"website", "javascript:alert(1)"},
		{"website", "ftp://example.com"},
		{"website", "https://bad url.com"},
		{"rating", -1},
		{"rating", 6},
	}
	for _, tc := range badValues {
		t.Run(tc.field, func(t *testing.T) {
			if _, err := s.ValidateRecord(map[string]any{tc.field: tc.val}); !errors.Is(err, ErrInvalidRecord) {
				t.Fatalf("field %s=%v: expected ErrInvalidRecord, got %v", tc.field, tc.val, err)
			}
		})
	}
}
