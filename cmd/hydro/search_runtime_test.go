package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/search"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestCollectionSearchEndpointAndSync(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "search_runtime.sqlite")
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatalf("ApplyMigrations: %v", err)
	}

	defs := []contenttypes.Definition{
		{
			ID:         "products",
			Label:      "Products",
			TitleField: "title",
			Public:     true,
			Drafts:     true,
			Fields: []contenttypes.Field{
				{ID: "title", Label: "Title", Kind: "text", Required: true, Searchable: true, SearchWeight: 8},
				{ID: "summary", Label: "Summary", Kind: "richtext", Searchable: true},
			},
		},
		{
			ID:         "notes",
			Label:      "Member Notes",
			TitleField: "title",
			Public:     false,
			AccessRules: &contenttypes.AccessRules{
				List: "@auth.id == owner_id",
				Read: "@auth.id == owner_id",
			},
			Fields: []contenttypes.Field{
				{ID: "title", Label: "Title", Kind: "text", Required: true, Searchable: true},
				{ID: "owner_id", Label: "Owner ID", Kind: "text", Filterable: true},
			},
		},
		{
			ID:     "internal_audit",
			Label:  "Internal",
			Public: false,
			Fields: []contenttypes.Field{
				{ID: "message", Label: "Message", Kind: "text", Searchable: true},
			},
		},
	}

	schemas := make([]collections.Schema, 0, len(defs))
	for _, d := range defs {
		schema, err := d.Schema()
		if err != nil {
			t.Fatalf("Schema %s: %v", d.ID, err)
		}
		schemas = append(schemas, schema)
	}

	app := &serveApp{
		cfg: config.Config{
			Database: config.Database{Dialect: database.SQLite, DSN: dbPath},
			I18N:     config.I18N{DefaultLocale: "en", Locales: []string{"en"}},
		},
		db:           db,
		modules:      map[string]bool{"collections": true},
		contentTypes: defs,
	}
	colSvc := collections.Service{
		Repository: collectionstore.Store{DB: db, Dialect: database.SQLite},
		Hooks:      app.collectionRecordHooks(),
	}
	if err := colSvc.SyncSchemas(ctx, schemas); err != nil {
		t.Fatalf("SyncSchemas: %v", err)
	}
	app.collectionService = colSvc
	app.initCollectionSearch()

	// Create published + draft products, owner-scoped notes, and private internal record.
	p1, err := colSvc.CreateRecord(ctx, "products", map[string]any{
		"title":   "Titanium Flask",
		"summary": "<p>Ultralight camp flask</p>",
		"status":  "published",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := colSvc.CreateRecord(ctx, "products", map[string]any{
		"title":   "Titanium Draft",
		"summary": "<p>Prototype</p>",
		"status":  "draft",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := colSvc.CreateRecord(ctx, "notes", map[string]any{
		"title":    "Titanium Buyer Checklist",
		"owner_id": "member-1",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := colSvc.CreateRecord(ctx, "internal_audit", map[string]any{
		"message": "Titanium vault secret",
	}); err != nil {
		t.Fatal(err)
	}

	// Anonymous search returns ONLY published public products (no drafts, no member notes, no private internal records).
	anonReq := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=titanium", nil)
	anonRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(anonRec, anonReq)
	if anonRec.Code != http.StatusOK {
		t.Fatalf("anon status=%d body=%s", anonRec.Code, anonRec.Body.String())
	}
	var resp struct {
		Data []search.CollectionHit `json:"data"`
		Meta map[string]any         `json:"meta"`
	}
	if err := json.Unmarshal(anonRec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 1 || resp.Data[0].RecordID != p1.ID || resp.Data[0].CollectionID != "products" {
		t.Fatalf("expected only published product hit for anon, got %+v", resp.Data)
	}

	// Update syncs document and Delete removes it.
	if _, err := colSvc.UpdateRecord(ctx, "products", p1.ID, map[string]any{
		"title":   "Steel Flask",
		"summary": "<p>Updated description</p>",
		"status":  "published",
	}); err != nil {
		t.Fatal(err)
	}
	steelReq := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=steel", nil)
	steelRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(steelRec, steelReq)
	if steelRec.Code != http.StatusOK || !strings.Contains(steelRec.Body.String(), "Steel Flask") {
		t.Fatalf("expected updated document in search, got status=%d body=%s", steelRec.Code, steelRec.Body.String())
	}

	// Admin search with include_drafts=true sees internal_audit + draft + notes.
	adminReq := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=titanium&include_drafts=true", nil).WithContext(
		auth.WithUser(ctx, &auth.User{ID: "admin-1", Email: "admin@example.test", Role: auth.RoleAdmin, Active: true}),
	)
	adminRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(adminRec, adminReq)
	if adminRec.Code != http.StatusOK {
		t.Fatalf("admin status=%d body=%s", adminRec.Code, adminRec.Body.String())
	}
	if err := json.Unmarshal(adminRec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 3 {
		t.Fatalf("expected 3 hits (draft, note, internal_audit) for admin, got %d: %+v", len(resp.Data), resp.Data)
	}

	// Deleting p1 removes it from search index.
	if err := colSvc.DeleteRecord(ctx, "products", p1.ID); err != nil {
		t.Fatal(err)
	}
	afterDeleteReq := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=steel", nil)
	afterDeleteRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(afterDeleteRec, afterDeleteReq)
	if err := json.Unmarshal(afterDeleteRec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 0 {
		t.Fatalf("expected deleted record removed from index, got %+v", resp.Data)
	}
}

func TestSearchReindexCommand(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "reindex.sqlite")
	ctDir := filepath.Join(tmp, "content-types")
	if err := os.MkdirAll(ctDir, 0o750); err != nil {
		t.Fatal(err)
	}
	yamlDef := `id: products
label: Products
title_field: title
public: true
fields:
  - id: title
    label: Title
    kind: text
    required: true
    searchable: true
    search_weight: 6
  - id: body
    label: Body
    kind: richtext
    searchable: true
`
	if err := os.WriteFile(filepath.Join(ctDir, "products.yaml"), []byte(yamlDef), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(tmp, "config.yaml")
	cfgYAML := "http:\n  address: 127.0.0.1:8080\ndatabase:\n  dialect: sqlite\n  dsn: \"" + filepath.ToSlash(dbPath) + "\"\ncontent_types_dir: \"" + filepath.ToSlash(ctDir) + "\"\n"
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	defs, err := contenttypes.LoadDir(ctDir)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	colSvc := collections.Service{Repository: collectionstore.Store{DB: db, Dialect: database.SQLite}}
	schema0, err := defs[0].Schema()
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := colSvc.SyncSchemas(ctx, []collections.Schema{schema0}); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if _, err := colSvc.CreateRecord(ctx, "products", map[string]any{"title": "Reindexed Bottle", "body": "<p>Clean alpine steel</p>"}); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	var stdout, stderr bytes.Buffer
	err = searchCommand([]string{"reindex", "--config", cfgPath, "--collection", "products", "--json"}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("searchCommand reindex failed: %v stderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"indexed":1`) {
		t.Fatalf("expected indexed:1 output, got %q", stdout.String())
	}

	// Verify indexed document is queryable through SQLIndexDriver.
	verifyDB, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer verifyDB.Close()
	res, err := (search.SQLIndexDriver{DB: verifyDB, Dialect: database.SQLite}).Search(ctx, search.CollectionQuery{
		CollectionIDs: []string{"products"},
		Text:          "Reindexed",
	})
	if err != nil || res.Total != 1 || res.Items[0].Title != "Reindexed Bottle" {
		t.Fatalf("expected reindexed item in FTS, err=%v res=%+v", err, res)
	}
}
