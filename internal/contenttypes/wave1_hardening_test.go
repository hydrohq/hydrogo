package contenttypes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
)

func TestServiceFailureMapsErrFXLockedToConflict(t *testing.T) {
	schema := collections.Schema{
		ID: "invoices",
		FXLock: &collections.FXLockConfig{
			CurrencyField: "currency",
			FXRateField:   "fx_rate",
		},
	}
	status, msg, fields := serviceFailure(collections.ErrFXLocked, schema)
	if status != http.StatusConflict {
		t.Fatalf("status=%d want 409 (msg=%q)", status, msg)
	}
	if fields["currency"] != "locked" || fields["fx_rate"] != "locked" {
		t.Fatalf("fields=%+v", fields)
	}
}

func TestCheckConditionalReadOnlyHandlesFloat64Numbers(t *testing.T) {
	def := Definition{
		ID: "quotes",
		Fields: []Field{
			{ID: "amount", Kind: "number"},
			{ID: "discount", Kind: "number", ReadOnlyWhen: "amount > 1000"},
		},
	}
	var api AdminAPI
	// Stored amount=5000 (float64 from JSON) MUST lock discount
	err := api.checkConditionalReadOnly(nil, def,
		map[string]any{"amount": float64(5000), "discount": float64(10)},
		map[string]any{"amount": float64(5000), "discount": float64(20)},
	)
	var he *hookError
	if !errors.As(err, &he) || he.status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 hookError when amount=5000 and discount changed, got %v", err)
	}
	// Stored amount=500 MUST NOT lock discount
	if err := api.checkConditionalReadOnly(nil, def,
		map[string]any{"amount": float64(500), "discount": float64(10)},
		map[string]any{"amount": float64(500), "discount": float64(20)},
	); err != nil {
		t.Fatalf("expected nil when amount=500, got %v", err)
	}
	// Unchanged locked field is allowed
	if err := api.checkConditionalReadOnly(nil, def,
		map[string]any{"amount": float64(5000), "discount": float64(10)},
		map[string]any{"amount": float64(5000), "discount": float64(10)},
	); err != nil {
		t.Fatalf("expected nil when locked field unchanged, got %v", err)
	}
}

func TestImportTemplateExcludesServerManagedLineAndFXRollups(t *testing.T) {
	dec := 2
	def := Definition{
		ID: "invoices",
		FXLock: &collections.FXLockConfig{
			CurrencyField:   "currency",
			FXRateField:     "fx_rate",
			AmountField:     "grand_total",
			BaseAmountField: "base_total",
		},
		Fields: []Field{
			{ID: "title", Kind: "text"},
			{ID: "currency", Kind: "text"},
			{ID: "fx_rate", Kind: "number", Decimals: &dec},
			{ID: "net_total", Kind: "number", Decimals: &dec},
			{ID: "tax_total", Kind: "number", Decimals: &dec},
			{ID: "wh_total", Kind: "number", Decimals: &dec},
			{ID: "grand_total", Kind: "number", Decimals: &dec},
			{ID: "base_total", Kind: "number", Decimals: &dec},
			{ID: "items", Kind: "lines", RollupField: "grand_total", NetRollupField: "net_total", TaxRollupField: "tax_total", WithholdingRollupField: "wh_total"},
		},
	}
	rows := BuildImportTemplate(def, false, nil)
	if len(rows) != 1 {
		t.Fatalf("rows=%d", len(rows))
	}
	for _, col := range rows[0] {
		switch col {
		case "net_total", "tax_total", "wh_total", "grand_total", "base_total":
			t.Fatalf("server-managed column %q leaked into import template header %v", col, rows[0])
		}
	}
}

func TestPublicAPIUpdatePreservesStatusAndOmittedFields(t *testing.T) {
	svc, types := newServiceFor(t, `id: reviews
label: Reviews
public: true
drafts: true
owner_field: author_email
access_rules:
  create: "public"
  update: "public"
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: body, label: Body, kind: text, required: true}
  - {id: author_email, label: Email, kind: text}
`)
	rec, err := svc.CreateRecord(context.Background(), "reviews", map[string]any{
		"title":        "Old",
		"body":         "Keep me",
		"status":       "draft",
		"author_email": "owner@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	pub := PublicAPI{
		Service: svc,
		Types:   types,
	}
	body, _ := json.Marshal(map[string]any{"title": "New", "status": "published", "author_email": "evil@example.com"})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/content/reviews/"+rec.ID, bytes.NewReader(body))
	req.SetPathValue("type", "reviews")
	req.SetPathValue("id", rec.ID)
	rw := httptest.NewRecorder()
	pub.Update(rw, req)
	if rw.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rw.Code, rw.Body.String())
	}
	after, err := svc.GetRecord(context.Background(), "reviews", rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Data["status"] != "draft" {
		t.Fatalf("status self-published: %v", after.Data["status"])
	}
	if after.Data["body"] != "Keep me" {
		t.Fatalf("omitted body wiped: %v", after.Data["body"])
	}
	if after.Data["author_email"] != "owner@example.com" {
		t.Fatalf("owner overwritten: %v", after.Data["author_email"])
	}
}
