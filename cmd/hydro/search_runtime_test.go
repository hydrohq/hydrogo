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
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/search"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/testdb"
	"github.com/hydrohq/hydrogo/modules/members"
	memberstore "github.com/hydrohq/hydrogo/modules/members/sqlstore"
)

func TestCollectionSearchEndpointAndSync(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "search_runtime.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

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

	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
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

	// Negative CLI argument & subcommand paths.
	if err := searchCommand(nil, &stdout, &stderr); err == nil {
		t.Fatal("expected error for missing search subcommand")
	}
	if err := searchCommand([]string{"reindex", "--config", cfgPath, "--collection", "nonexistent"}, &stdout, &stderr); err == nil {
		t.Fatal("expected error for unknown --collection")
	}
	if err := searchCommand([]string{"reindex", "--config", cfgPath, "extra"}, &stdout, &stderr); err == nil {
		t.Fatal("expected error for extra CLI args")
	}
}

func TestCollectionSearchRowRulesCacheAndMultiTenant(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "search_acl.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mStore := memberstore.Store{DB: db, Dialect: database.SQLite}
	mSvc := members.Service{
		Members:     mStore,
		Sessions:    memberstore.SessionStore{DB: db, Dialect: database.SQLite},
		Audit:       memberstore.AuditStore{DB: db, Dialect: database.SQLite},
		ArgonParams: auth.DefaultArgon2Params,
	}
	m1, err := mSvc.Register(ctx, "owner@example.test", "StrongPass!2026")
	if err != nil {
		t.Fatal(err)
	}
	m2, err := mSvc.Register(ctx, "other@example.test", "StrongPass!2026")
	if err != nil {
		t.Fatal(err)
	}
	tok1, _, err := mSvc.CreateSession(ctx, m1.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok2, _, err := mSvc.CreateSession(ctx, m2.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	defs := []contenttypes.Definition{
		{
			ID: "public_faq", Label: "FAQ", TitleField: "title", Public: true,
			Fields: []contenttypes.Field{{ID: "title", Label: "Title", Kind: "text", Required: true, Searchable: true}},
		},
		{
			ID: "member_notes", Label: "Notes", TitleField: "title", Public: false,
			AccessRules: &contenttypes.AccessRules{List: "@auth.id == owner_id", Read: "@auth.id == owner_id"},
			Fields: []contenttypes.Field{
				{ID: "title", Label: "Title", Kind: "text", Required: true, Searchable: true},
				{ID: "owner_id", Label: "Owner", Kind: "text", Filterable: true},
			},
		},
	}

	app := &serveApp{
		cfg: config.Config{
			Database: config.Database{Dialect: database.SQLite, DSN: dbPath},
			I18N:     config.I18N{DefaultLocale: "en", Locales: []string{"en"}},
		},
		db:            db,
		modules:       map[string]bool{"collections": true, "members": true},
		contentTypes:  defs,
		memberService: mSvc,
	}
	colSvc := collections.Service{
		Repository: collectionstore.Store{DB: db, Dialect: database.SQLite},
		Hooks:      app.collectionRecordHooks(),
	}
	s0, _ := defs[0].Schema()
	s1, _ := defs[1].Schema()
	if err := colSvc.SyncSchemas(ctx, []collections.Schema{s0, s1}); err != nil {
		t.Fatal(err)
	}
	app.collectionService = colSvc
	app.initCollectionSearch()

	if _, err := colSvc.CreateRecord(ctx, "public_faq", map[string]any{"title": "Alpine Care"}); err != nil {
		t.Fatal(err)
	}
	if _, err := colSvc.CreateRecord(ctx, "member_notes", map[string]any{"title": "Alpine Secret", "owner_id": m1.ID}); err != nil {
		t.Fatal(err)
	}

	// Owner m1 sees public_faq + own member_notes with private Cache-Control.
	r1 := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=alpine", nil)
	r1.Header.Set("Authorization", "Bearer "+tok1)
	rec1 := httptest.NewRecorder()
	app.handlePublicCollectionSearch(rec1, r1)
	if rec1.Code != http.StatusOK || rec1.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("m1 status=%d cache=%q body=%s", rec1.Code, rec1.Header().Get("Cache-Control"), rec1.Body.String())
	}
	if !strings.Contains(rec1.Body.String(), "Alpine Secret") || !strings.Contains(rec1.Body.String(), "Alpine Care") {
		t.Fatalf("expected owner note and faq for m1, got %s", rec1.Body.String())
	}

	// Other member m2 MUST NOT see m1's row-owned note.
	r2 := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=alpine", nil)
	r2.Header.Set("Authorization", "Bearer "+tok2)
	rec2 := httptest.NewRecorder()
	app.handlePublicCollectionSearch(rec2, r2)
	if rec2.Code != http.StatusOK || strings.Contains(rec2.Body.String(), "Alpine Secret") {
		t.Fatalf("m2 leaked owner row: %s", rec2.Body.String())
	}

	// Anon public query gets public cache header and validation rejects bad method/limit/empty q.
	anonRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(anonRec, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=alpine&collections=public_faq", nil))
	if anonRec.Code != http.StatusOK || anonRec.Header().Get("Cache-Control") != "public, max-age=15" {
		t.Fatalf("anon cache=%q status=%d", anonRec.Header().Get("Cache-Control"), anonRec.Code)
	}
	for _, tc := range []struct {
		method string
		url    string
		code   int
	}{
		{http.MethodPost, "/api/v1/search?q=alpine", http.StatusMethodNotAllowed},
		{http.MethodGet, "/api/v1/search?q=", http.StatusBadRequest},
		{http.MethodGet, "/api/v1/search?q=ok&limit=999", http.StatusBadRequest},
		{http.MethodGet, "/api/v1/search?q=ok&offset=-1", http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		app.handlePublicCollectionSearch(w, httptest.NewRequest(tc.method, tc.url, nil))
		if w.Code != tc.code {
			t.Fatalf("%s %s status=%d want %d", tc.method, tc.url, w.Code, tc.code)
		}
	}

	// Multi-tenant enforcement fails closed without tenant scope.
	app.requireTenantScope = true
	noScopeRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(noScopeRec, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=alpine", nil))
	if noScopeRec.Code != http.StatusForbidden {
		t.Fatalf("missing tenant scope status=%d want 403", noScopeRec.Code)
	}
	tScope, _ := tenant.NewScope("t1", "t1")
	scopedRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(scopedRec, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=alpine", nil).WithContext(tenant.WithScope(ctx, tScope)))
	if scopedRec.Code != http.StatusOK || strings.Contains(scopedRec.Body.String(), "Alpine Care") {
		t.Fatalf("tenant t1 should not see default scope docs: code=%d body=%s", scopedRec.Code, scopedRec.Body.String())
	}
}

func TestPublicCollectionSearch_SynonymsEndToEnd(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "synonym-search.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	defs := []contenttypes.Definition{
		{
			ID:         "catalog",
			Label:      "Catalog",
			TitleField: "title",
			Public:     true,
			SearchSynonyms: []contenttypes.SearchSynonym{
				{Synonyms: []string{"rucksack", "backpack"}},
			},
			Fields: []contenttypes.Field{
				{ID: "title", Label: "Title", Kind: "text", Required: true, Searchable: true, SearchWeight: 6},
				{ID: "details", Label: "Details", Kind: "textarea", Searchable: true},
			},
		},
		{
			ID:         "glossary",
			Label:      "Glossary",
			TitleField: "title",
			Public:     true,
			Fields: []contenttypes.Field{
				{ID: "title", Label: "Title", Kind: "text", Required: true, Searchable: true},
			},
		},
	}

	schemas := make([]collections.Schema, 0, len(defs))
	for _, def := range defs {
		schema, err := def.Schema()
		if err != nil {
			t.Fatal(err)
		}
		schemas = append(schemas, schema)
	}

	app := &serveApp{
		db: db,
		cfg: config.Config{
			Database: config.Database{Dialect: database.SQLite, DSN: dbPath},
			I18N:     config.I18N{DefaultLocale: "en", Locales: []string{"en"}},
			Search: config.Search{
				Driver: "sql",
				Synonyms: []config.SearchSynonym{
					{Term: "bakpack", Synonyms: []string{"backpack"}},
				},
			},
		},
		modules:      map[string]bool{"collections": true},
		contentTypes: defs,
	}
	colSvc := collections.Service{
		Repository: collectionstore.Store{DB: db, Dialect: database.SQLite},
		Hooks:      app.collectionRecordHooks(),
	}
	if err := colSvc.SyncSchemas(ctx, schemas); err != nil {
		t.Fatal(err)
	}
	app.collectionService = colSvc
	app.initCollectionSearch()

	if _, err := colSvc.CreateRecord(ctx, "catalog", map[string]any{
		"title":   "Trail Rucksack 30L",
		"details": "Durable daypack for mountain trails",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := colSvc.CreateRecord(ctx, "glossary", map[string]any{
		"title": "Rucksack Definition",
	}); err != nil {
		t.Fatal(err)
	}

	// Collection-scoped synonym matches "backpack" -> "Rucksack" inside catalog.
	rec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(rec, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=backpack&collections=catalog", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Trail Rucksack 30L") {
		t.Fatalf("expected catalog synonym hit for backpack->rucksack, status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Querying unrelated collection "glossary" alone must not inherit catalog's local synonyms.
	otherRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(otherRec, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=backpack&collections=glossary", nil))
	if otherRec.Code != http.StatusOK || strings.Contains(otherRec.Body.String(), "Rucksack Definition") {
		t.Fatalf("expected catalog synonym not to apply to glossary-only search, body=%s", otherRec.Body.String())
	}

	// Global typo synonym in config matches across search.
	typoRec := httptest.NewRecorder()
	app.handlePublicCollectionSearch(typoRec, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=bakpack&collections=catalog", nil))
	if typoRec.Code != http.StatusOK {
		t.Fatalf("unexpected typo query status=%d body=%s", typoRec.Code, typoRec.Body.String())
	}
	// Note: "bakpack" expands via one-way config synonym to "backpack", matching if "backpack" appears in catalog.
	if _, err := colSvc.CreateRecord(ctx, "catalog", map[string]any{
		"title":   "Urban Backpack 20L",
		"details": "Commuter backpack",
	}); err != nil {
		t.Fatal(err)
	}
	typoRec2 := httptest.NewRecorder()
	app.handlePublicCollectionSearch(typoRec2, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=bakpack&collections=catalog", nil))
	if typoRec2.Code != http.StatusOK || !strings.Contains(typoRec2.Body.String(), "Urban Backpack 20L") {
		t.Fatalf("expected global typo synonym bakpack->backpack to match, status=%d body=%s", typoRec2.Code, typoRec2.Body.String())
	}
}
