package search

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
)

func openCollectionSearchTestDB(t *testing.T) database.QueryExecutor {
	t.Helper()
	db, err := database.Open(context.Background(), database.SQLite, filepath.Join(t.TempDir(), "search.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ddl, err := os.ReadFile(filepath.Join("..", "..", "migrations", "202612120001_collection_search", "sqlite.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(ddl)); err != nil {
		t.Fatalf("apply collection search sqlite ddl: %v", err)
	}
	return db
}

func TestBuildDocument(t *testing.T) {
	def := contenttypes.Definition{
		ID:         "products",
		Label:      "Products",
		TitleField: "name",
		Public:     true,
		Drafts:     true,
		Fields: []contenttypes.Field{
			{ID: "name", Label: "Name", Kind: "text", Searchable: true, SearchWeight: 8},
			{ID: "body", Label: "Body", Kind: "richtext", Searchable: true},
			{ID: "internal_sku", Label: "SKU", Kind: "text", Searchable: false},
		},
	}

	doc, ok := BuildDocument(def, "tenant_a", collections.Record{
		ID:        "rec_1",
		UpdatedAt: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC),
		Data: map[string]any{
			"name":         "Hydro Jacket",
			"body":         "<p>Waterproof <strong>alpine</strong> shell &amp; fleece</p>",
			"internal_sku": "SECRET-999",
			"status":       "published",
		},
	}, "en")
	if !ok {
		t.Fatal("expected BuildDocument to succeed")
	}
	if doc.Title != "Hydro Jacket" || doc.WeightTitle != 8 || doc.Status != "published" || doc.Locale != "en" {
		t.Fatalf("unexpected doc metadata: %+v", doc)
	}
	if !strings.Contains(doc.Body, "Waterproof alpine shell & fleece") {
		t.Fatalf("expected stripped HTML body, got %q", doc.Body)
	}
	if strings.Contains(doc.Body, "SECRET-999") {
		t.Fatalf("non-searchable field leaked into indexed body: %q", doc.Body)
	}

	unsearchable := contenttypes.Definition{
		ID:     "logs",
		Label:  "Logs",
		Public: true,
		Fields: []contenttypes.Field{{ID: "code", Label: "Code", Kind: "text"}},
	}
	if _, ok := BuildDocument(unsearchable, "", collections.Record{ID: "1", Data: map[string]any{"code": "abc"}}, ""); ok {
		t.Fatal("expected collection without searchable fields not to build an index document")
	}
}

func TestSQLIndexDriverSQLiteSearchAndIsolation(t *testing.T) {
	db := openCollectionSearchTestDB(t)
	driver := SQLIndexDriver{DB: db, Dialect: database.SQLite}
	ctx := context.Background()

	now := time.Now().UTC()
	err := driver.Upsert(ctx,
		IndexDocument{TenantID: "t1", CollectionID: "products", RecordID: "p1", Locale: "en", Status: "published", Title: "Titanium Bottle", Body: "Titanium Bottle insulated", WeightTitle: 8, UpdatedAt: now},
		IndexDocument{TenantID: "t1", CollectionID: "products", RecordID: "p2", Locale: "en", Status: "published", Title: "Steel Cap", Body: "Replacement lid with titanium washer", WeightTitle: 2, UpdatedAt: now},
		IndexDocument{TenantID: "t1", CollectionID: "products", RecordID: "p3", Locale: "en", Status: "draft", Title: "Titanium Prototype", Body: "Unreleased titanium bottle", WeightTitle: 5, UpdatedAt: now},
		IndexDocument{TenantID: "t2", CollectionID: "products", RecordID: "p4", Locale: "en", Status: "published", Title: "Foreign Titanium", Body: "Other tenant titanium item", WeightTitle: 5, UpdatedAt: now},
		IndexDocument{TenantID: "t1", CollectionID: "articles", RecordID: "a1", Locale: "tr", Status: "published", Title: "Titanium Rehber", Body: "Detayli rehber", WeightTitle: 4, UpdatedAt: now},
	)
	if err != nil {
		t.Fatal(err)
	}

	// Default public search hides drafts and foreign tenants, and ranks title weight higher.
	res, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"products"},
		Text:          "titan",
		Locale:        "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("expected 2 published t1 product hits, got total=%d len=%d", res.Total, len(res.Items))
	}
	if res.Items[0].RecordID != "p1" || res.Items[1].RecordID != "p2" {
		t.Fatalf("expected weighted title match p1 first, got %+v", res.Items)
	}

	// Drafts visible only when IncludeDrafts is true.
	withDrafts, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"products"},
		Text:          "prototype",
		IncludeDrafts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if withDrafts.Total != 1 || withDrafts.Items[0].RecordID != "p3" {
		t.Fatalf("expected draft hit when IncludeDrafts=true, got %+v", withDrafts)
	}

	// FTS syntax characters must not break queries.
	if _, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"products", "articles"},
		Text:          `titanium "AND" (OR): *`,
	}); err != nil {
		t.Fatalf("unexpected FTS syntax error: %v", err)
	}

	// Delete removes record from FTS index.
	if err := driver.Delete(ctx, "t1", "products", "p2"); err != nil {
		t.Fatal(err)
	}
	afterDelete, err := driver.Search(ctx, CollectionQuery{TenantID: "t1", CollectionIDs: []string{"products"}, Text: "washer"})
	if err != nil {
		t.Fatal(err)
	}
	if afterDelete.Total != 0 {
		t.Fatalf("expected deleted record gone from FTS, got %+v", afterDelete)
	}

	// ResetCollection clears only one collection for that tenant.
	if err := driver.ResetCollection(ctx, "t1", "products"); err != nil {
		t.Fatal(err)
	}
	t1AfterReset, err := driver.Search(ctx, CollectionQuery{TenantID: "t1", CollectionIDs: []string{"products", "articles"}, Text: "titanium"})
	if err != nil {
		t.Fatal(err)
	}
	if t1AfterReset.Total != 1 || t1AfterReset.Items[0].RecordID != "a1" {
		t.Fatalf("expected only article a1 left for t1, got %+v", t1AfterReset)
	}
}

func TestMeilisearchDriverHTTP(t *testing.T) {
	var seenPaths []string
	var seenAuth []string
	var lastFilter string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPaths = append(seenPaths, r.Method+" "+r.URL.Path)
		seenAuth = append(seenAuth, r.Header.Get("Authorization"))
		body, _ := io.ReadAll(r.Body)

		switch r.URL.Path {
		case "/indexes/hydro_idx/documents":
			var docs []meiliDocPayload
			if err := json.Unmarshal(body, &docs); err != nil || len(docs) != 1 || docs[0].RecordID != "rec_1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"taskUid":1}`))
		case "/indexes/hydro_idx/search":
			var req struct {
				Filter string `json:"filter"`
			}
			_ = json.Unmarshal(body, &req)
			lastFilter = req.Filter
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"hits":[{"collection_id":"products","record_id":"rec_1","locale":"tr","status":"published","title":"Jacket","body":"Alpine jacket","updated_at":"2026-12-12T10:00:00Z","_rankingScore":0.95}],"totalHits":1}`))
		case "/indexes/hydro_idx/documents/delete":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"taskUid":2}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	driver := MeilisearchDriver{BaseURL: srv.URL, APIKey: "master-secret", Index: "hydro_idx", HTTPClient: srv.Client()}
	ctx := context.Background()
	if err := driver.Upsert(ctx, IndexDocument{TenantID: "t1", CollectionID: "products", RecordID: "rec_1", Locale: "tr", Status: "published", Title: "Jacket", Body: "Alpine jacket", WeightTitle: 5}); err != nil {
		t.Fatal(err)
	}
	res, err := driver.Search(ctx, CollectionQuery{TenantID: "t1", CollectionIDs: []string{"products"}, Text: "jacket", Locale: "tr"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].Score != 0.95 {
		t.Fatalf("unexpected search response: %+v", res)
	}
	if !strings.Contains(lastFilter, `tenant_id = "t1"`) || !strings.Contains(lastFilter, `status = "published"`) {
		t.Fatalf("expected tenant and published filters, got %q", lastFilter)
	}
	if err := driver.Delete(ctx, "t1", "products", "rec_1"); err != nil {
		t.Fatal(err)
	}
	if err := driver.ResetCollection(ctx, "t1", "products"); err != nil {
		t.Fatal(err)
	}
	for _, h := range seenAuth {
		if h != "Bearer master-secret" {
			t.Fatalf("expected bearer token on every call, got %q", h)
		}
	}
	if len(seenPaths) != 4 {
		t.Fatalf("expected 4 requests, got %v", seenPaths)
	}
}
