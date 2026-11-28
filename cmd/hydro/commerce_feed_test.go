package main

import (
	"context"
	"encoding/xml"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/commerce"
	commercestore "github.com/hydrohq/hydrogo/modules/commerce/repository/sqlstore"
	"github.com/hydrohq/hydrogo/modules/site"
	sitestore "github.com/hydrohq/hydrogo/modules/site/repository/sqlstore"
)

func TestCommerceMerchantFeedProvider(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "feed.sqlite"))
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
			ID: "categories", Label: "Categories", Public: true,
			Fields: []contenttypes.Field{
				{ID: "name", Label: "Name", Kind: "text", Required: true},
				{ID: "slug", Label: "Slug", Kind: "text", Required: true},
			},
		},
		{
			ID: "products", Label: "Products", Public: true, Drafts: true,
			Actions: []adminstudio.Action{{Label: "Open", Href: "/urun/{slug}"}},
			Fields: []contenttypes.Field{
				{ID: "name", Label: "Name", Kind: "text", Required: true},
				{ID: "slug", Label: "Slug", Kind: "text", Required: true},
				{ID: "category", Label: "Category", Kind: "relation", To: "categories"},
				{ID: "description", Label: "Description", Kind: "richtext"},
				{ID: "cover_image", Label: "Cover", Kind: "media", Required: true},
				{ID: "base_price", Label: "Base Price", Kind: "number", Required: true},
				{ID: "currency", Label: "Currency", Kind: "text", Required: true},
				{ID: "sku", Label: "SKU", Kind: "text"},
			},
		},
		{
			ID: "variants", Label: "Variants", Public: true,
			Fields: []contenttypes.Field{
				{ID: "product", Label: "Product", Kind: "relation", To: "products", Required: true},
				{ID: "sku", Label: "SKU", Kind: "text", Required: true},
				{ID: "size", Label: "Size", Kind: "text"},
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

	cat, err := colSvc.CreateRecord(ctx, "categories", map[string]any{"name": "Artisan Cheese", "slug": "cheese"})
	if err != nil {
		t.Fatal(err)
	}
	publishedProd, err := colSvc.CreateRecord(ctx, "products", map[string]any{
		"name":                   "Aged Highland Cheese",
		"slug":                   "aged-highland-cheese",
		"category":               cat.ID,
		"description":            "Rich cave-aged wheel.",
		"cover_image":            "/catalog/highland-cheese.webp",
		"base_price":             400.0,
		"currency":               "TRY",
		"sku":                    "PROD-CHEESE",
		contenttypes.StatusField: contenttypes.StatusPublished,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Unpublished draft product must not leak into Google Shopping feed.
	_, err = colSvc.CreateRecord(ctx, "products", map[string]any{
		"name":                   "Secret Draft Cheese",
		"slug":                   "secret-draft-cheese",
		"cover_image":            "/catalog/draft.webp",
		"base_price":             300.0,
		"currency":               "TRY",
		contenttypes.StatusField: contenttypes.StatusDraft,
	})
	if err != nil {
		t.Fatal(err)
	}

	var500, err := colSvc.CreateRecord(ctx, "variants", map[string]any{
		"product":        publishedProd.ID,
		"sku":            "VAR-CHEESE-500",
		"size":           "500 g",
		"price_override": 420.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = colSvc.CreateRecord(ctx, "variants", map[string]any{
		"product":        publishedProd.ID,
		"sku":            "VAR-CHEESE-1000",
		"size":           "1 kg",
		"price_override": 800.0,
	})
	if err != nil {
		t.Fatal(err)
	}

	sStore := sitestore.Store{Dialect: database.SQLite}
	_ = sStore.UpsertSetting(ctx, db, site.Setting{Key: "site.title", Value: "Highland Dairy"})
	_ = sStore.UpsertSetting(ctx, db, site.Setting{Key: "site.description", Value: "Direct from mountain pastures."})

	app := &serveApp{
		cfg: config.Config{
			HTTP: config.HTTP{
				SiteURL:      "https://dairy.example.test",
				PublicOrigin: "https://dairy.example.test",
			},
			Database: config.Database{Dialect: database.SQLite},
		},
		db:                db,
		transactioner:     database.NewTransactor(db),
		modules:           map[string]bool{"site": true, "commerce": true, "collections": true},
		siteStore:         sStore,
		collectionService: colSvc,
		contentTypes:      defs,
	}

	commSvc := commerce.Service{
		Transactions: app.transactioner,
		Repository:   commercestore.Store{Dialect: database.SQLite},
		Prices:       catalogPrices{records: func() collections.Service { return colSvc }},
	}
	if _, err := commSvc.SetStock(ctx, var500.ID, 7); err != nil {
		t.Fatal(err)
	}

	feed, err := app.commerceMerchantFeedProvider(commSvc)(ctx)
	if err != nil {
		t.Fatalf("feed provider failed: %v", err)
	}
	if len(feed.Items) != 2 {
		t.Fatalf("got %d feed items, want 2: %+v", len(feed.Items), feed.Items)
	}

	xmlBytes, err := commerce.RenderMerchantFeed(feed)
	if err != nil {
		t.Fatalf("render failed: %v", err)
	}
	xmlText := string(xmlBytes)
	if strings.Contains(xmlText, "secret-draft-cheese") {
		t.Fatalf("draft product leaked into XML: %s", xmlText)
	}
	if !strings.Contains(xmlText, "https://dairy.example.test/urun/aged-highland-cheese") {
		t.Fatalf("custom product action path missing in XML: %s", xmlText)
	}
	if !strings.Contains(xmlText, "<g:availability>in_stock</g:availability>") || !strings.Contains(xmlText, "<g:availability>out_of_stock</g:availability>") {
		t.Fatalf("expected one in_stock and one out_of_stock variant: %s", xmlText)
	}
	var doc struct {
		XMLName xml.Name `xml:"rss"`
	}
	if err := xml.Unmarshal(xmlBytes, &doc); err != nil {
		t.Fatalf("invalid XML output: %v", err)
	}
}
