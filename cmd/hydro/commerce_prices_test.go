package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

func TestToPriceConvertsTwoDecimalCatalogPricesToCents(t *testing.T) {
	cases := []struct {
		in   any
		want int64
	}{{499.9, 49990}, {0.1, 10}, {19.99, 1999}, {1234.565, 123457}, {float64(10), 1000}}
	for _, tc := range cases {
		price, err := toPrice(tc.in, "TRY")
		if err != nil || price.Cents != tc.want || price.Currency != "TRY" {
			t.Errorf("toPrice(%v) = %+v, %v; want %d TRY", tc.in, price, err, tc.want)
		}
	}
	for _, bad := range []any{nil, "499.90", -1.0} {
		if _, err := toPrice(bad, "TRY"); !errors.Is(err, commerce.ErrUnknownVariant) {
			t.Errorf("toPrice(%v) must refuse to sell, got %v", bad, err)
		}
	}
}

func TestCatalogPricesVariantFallback(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "prices.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	colSvc := collections.Service{Repository: collectionstore.Store{DB: db, Dialect: database.SQLite}}
	defs := []contenttypes.Definition{
		{
			ID: "products", Label: "Products", Public: true, Drafts: true,
			Fields: []contenttypes.Field{
				{ID: "name", Label: "Name", Kind: "text", Required: true},
				{ID: "slug", Label: "Slug", Kind: "text", Required: true},
				{ID: "base_price", Label: "Base Price", Kind: "number", Required: true},
				{ID: "currency", Label: "Currency", Kind: "text", Required: true},
			},
		},
		{
			ID: "variants", Label: "Variants", Public: true,
			Fields: []contenttypes.Field{
				{ID: "product", Label: "Product", Kind: "relation", To: "products", Required: true},
				{ID: "sku", Label: "SKU", Kind: "text", Required: true},
				{ID: "price_override", Label: "Override", Kind: "number"},
			},
		},
	}
	schemas, err := contenttypes.Schemas(defs)
	if err != nil {
		t.Fatal(err)
	}
	if err := colSvc.SyncSchemas(ctx, schemas); err != nil {
		t.Fatal(err)
	}

	prod, err := colSvc.CreateRecord(ctx, "products", map[string]any{
		"name":                   "Kars Kaşar",
		"slug":                   "kars-kasar",
		"base_price":             450.0,
		"currency":               "TRY",
		contenttypes.StatusField: contenttypes.StatusPublished,
	})
	if err != nil {
		t.Fatal(err)
	}

	varPositive, err := colSvc.CreateRecord(ctx, "variants", map[string]any{
		"product":        prod.ID,
		"sku":            "KASAR-1KG",
		"price_override": 600.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	varOmitted, err := colSvc.CreateRecord(ctx, "variants", map[string]any{
		"product": prod.ID,
		"sku":     "KASAR-STD",
	})
	if err != nil {
		t.Fatal(err)
	}
	varNil, err := colSvc.CreateRecord(ctx, "variants", map[string]any{
		"product":        prod.ID,
		"sku":            "KASAR-NIL",
		"price_override": nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	varZero, err := colSvc.CreateRecord(ctx, "variants", map[string]any{
		"product":        prod.ID,
		"sku":            "KASAR-ZERO",
		"price_override": 0.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	varNegative, err := colSvc.CreateRecord(ctx, "variants", map[string]any{
		"product":        prod.ID,
		"sku":            "KASAR-NEG",
		"price_override": -10.0,
	})
	if err != nil {
		t.Fatal(err)
	}

	pricer := catalogPrices{records: func() collections.Service { return colSvc }}

	cases := []struct {
		name      string
		id        string
		wantCents int64
	}{
		{name: "positive override wins", id: varPositive.ID, wantCents: 60000},
		{name: "omitted override uses base_price", id: varOmitted.ID, wantCents: 45000},
		{name: "nil override uses base_price", id: varNil.ID, wantCents: 45000},
		{name: "zero override uses base_price", id: varZero.ID, wantCents: 45000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pricer.UnitPrice(ctx, tc.id)
			if err != nil {
				t.Fatalf("UnitPrice(%s) unexpected error: %v", tc.id, err)
			}
			if got.Cents != tc.wantCents || got.Currency != "TRY" {
				t.Fatalf("got (%d, %s), want (%d, TRY)", got.Cents, got.Currency, tc.wantCents)
			}
		})
	}

	if _, err := pricer.UnitPrice(ctx, varNegative.ID); !errors.Is(err, commerce.ErrUnknownVariant) {
		t.Fatalf("negative price_override err = %v, want wrapping ErrUnknownVariant", err)
	}
}
