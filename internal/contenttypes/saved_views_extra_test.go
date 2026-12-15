package contenttypes

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func savedViewTestHandler(t *testing.T, db *sql.DB, defs []Definition, actor string, write bool, perms ...string) http.Handler {
	t.Helper()
	schemas, err := Schemas(defs)
	if err != nil {
		t.Fatal(err)
	}
	colStore := collectionstore.Store{DB: db, Dialect: database.SQLite}
	svc := collections.Service{Repository: colStore}
	scope, _ := tenant.NewScope("default", "default")
	if err := svc.SyncSchemas(tenant.WithScope(context.Background(), scope), schemas); err != nil {
		t.Fatal(err)
	}
	viewStore := &SavedViewStore{DB: db, Dialect: database.SQLite}
	mux := adminMux(AdminAPI{
		Service:    svc,
		Types:      defs,
		SavedViews: viewStore,
		Actor:      func(*http.Request) string { return actor },
		Authorize:  func(_ *http.Request, w bool) bool { return !w || write },
		Can: func(_ *http.Request, perm string) bool {
			for _, p := range perms {
				if p == perm {
					return true
				}
			}
			return false
		},
	})
	return mux
}

const savedViewLinesYAML = `id: invoice_views
label: Invoice Views
fields:
  - {id: title, label: Title, kind: text, filterable: true}
  - {id: amount, label: Amount, kind: number, decimals: 2, filterable: true}
  - {id: stage, label: Stage, kind: select, options: [open, paid], filterable: true}
  - {id: margin, label: Margin, kind: number, decimals: 2, filterable: true, read_permission: invoice_views.margin.read}
  - {id: total, label: Total, kind: number, decimals: 2, filterable: true}
  - id: lines
    label: Lines
    kind: lines
    quantity_field: quantity
    unit_price_field: unit_price
    total_field: line_total
    rollup_field: total
    fields:
      - {id: quantity, label: Quantity, kind: number, decimals: 3}
      - {id: unit_price, label: Unit price, kind: number, decimals: 2, read_permission: invoice_views.unit_price.read}
      - {id: line_total, label: Total, kind: number, decimals: 2}
`

func TestSavedViewsLineRollupSanitization(t *testing.T) {
	db := migratedSQLite(t)
	loader := func(yaml string) Definition {
		t.Helper()
		defs, err := loadDefinitionFile(t, yaml)
		if err != nil {
			t.Fatal(err)
		}
		return defs[0]
	}
	// loadDefinitionFile is a helper in calendar_test.go.
	def := loader(savedViewLinesYAML)
	alice := savedViewTestHandler(t, db, []Definition{def}, "alice@example.test", true, "invoice_views.margin.read", "invoice_views.unit_price.read")
	bob := savedViewTestHandler(t, db, []Definition{def}, "bob@example.test", true)
	base := AdminAPIPath + "/invoice_views/saved-views"

	// Alice can read the line cells behind the rollup: she may save a shared
	// view filtered, sorted and columned on total.
	created, _ := call(t, alice, http.MethodPost, base, `{"name":"Big totals","shared":true,"config":{"filters":[{"field":"total","op":"gt","value":"100"}],"sort":"-total","columns":["title","total"]}}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("alice create shared rollup view: %d %s", created.Code, created.Body)
	}
	// Bob cannot read unit_price, so total (the rollup) must be stripped from
	// filters, sort and columns of the shared view.
	list, body := call(t, bob, http.MethodGet, base, "")
	if list.Code != http.StatusOK {
		t.Fatalf("bob list: %d %s", list.Code, list.Body)
	}
	views := body["data"].([]any)
	if len(views) != 1 {
		t.Fatalf("bob visible views = %d, want 1", len(views))
	}
	cfg := views[0].(map[string]any)["config"].(map[string]any)
	if flts, _ := cfg["filters"].([]any); len(flts) != 0 {
		t.Fatalf("rollup filter survived for bob: %v", cfg["filters"])
	}
	if sort, _ := cfg["sort"].(string); sort != "" {
		t.Fatalf("rollup sort survived for bob: %q", sort)
	}
	cols, _ := cfg["columns"].([]any)
	if len(cols) != 1 || cols[0] != "title" {
		t.Fatalf("rollup column survived for bob: %v", cfg["columns"])
	}
	// Bob's own save referencing the hidden rollup is rejected.
	for _, bad := range []string{
		`{"name":"Bad filter","shared":false,"config":{"filters":[{"field":"total","op":"gt","value":"100"}]}}`,
		`{"name":"Bad sort","shared":false,"config":{"sort":"-total"}}`,
		`{"name":"Bad col","shared":false,"config":{"columns":["total"]}}`,
	} {
		if resp, _ := call(t, bob, http.MethodPost, base, bad); resp.Code != http.StatusBadRequest {
			t.Fatalf("bob %s: got %d %s", bad, resp.Code, resp.Body)
		}
	}
}

func TestSavedViewsDropStaleSchemaFields(t *testing.T) {
	db := migratedSQLite(t)
	const yamlV1 = `id: invoices
label: Invoices
fields:
  - {id: title, label: Title, kind: text, filterable: true}
  - {id: stage, label: Stage, kind: select, options: [open, paid], filterable: true}
  - {id: legacy, label: Legacy code, kind: text, filterable: true}
`
	const yamlV2 = `id: invoices
label: Invoices
fields:
  - {id: title, label: Title, kind: text, filterable: true}
  - {id: stage, label: Stage, kind: select, options: [open, paid], filterable: true}
`
	defV1, err := loadDefinitionFile(t, yamlV1)
	if err != nil {
		t.Fatal(err)
	}
	defV2, err := loadDefinitionFile(t, yamlV2)
	if err != nil {
		t.Fatal(err)
	}
	alice := savedViewTestHandler(t, db, defV1, "alice@example.test", true)
	base := AdminAPIPath + "/invoices/saved-views"
	created, _ := call(t, alice, http.MethodPost, base, `{"name":"Legacy view","shared":false,"config":{"filters":[{"field":"legacy","op":"eq","value":"L-1"},{"field":"stage","op":"eq","value":"open"}],"sort":"-legacy","columns":["title","legacy","stage"]}}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}

	// After the schema drops "legacy", listing sanitizes the stored view
	// instead of returning a config that the list API rejects with 400.
	aliceV2 := savedViewTestHandler(t, db, defV2, "alice@example.test", true)
	list, body := call(t, aliceV2, http.MethodGet, base, "")
	if list.Code != http.StatusOK {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	views := body["data"].([]any)
	if len(views) != 1 {
		t.Fatalf("views = %v", views)
	}
	view := views[0].(map[string]any)
	cfg := view["config"].(map[string]any)
	flts, _ := cfg["filters"].([]any)
	if len(flts) != 1 || flts[0].(map[string]any)["field"] != "stage" {
		t.Fatalf("stale filter not dropped: %v", cfg["filters"])
	}
	if sort, _ := cfg["sort"].(string); sort != "" {
		t.Fatalf("stale sort not dropped: %q", sort)
	}
	cols, _ := cfg["columns"].([]any)
	if len(cols) != 2 || cols[0] != "title" || cols[1] != "stage" {
		t.Fatalf("stale column not dropped: %v", cfg["columns"])
	}
	// PATCH with the sanitized config works and clears the stale entries.
	patchBody := `{"name":"Legacy view renamed","shared":false,"config":` + mustJSON(t, cfg) + `}`
	if resp, _ := call(t, aliceV2, http.MethodPatch, base+"/"+view["id"].(string), patchBody); resp.Code != http.StatusOK {
		t.Fatalf("patch sanitized view: %d %s", resp.Code, resp.Body)
	}
	// Applying the view's filter through the list API is not rejected.
	if resp, _ := call(t, aliceV2, http.MethodGet, AdminAPIPath+"/invoices?filter%5Bstage%5D=open", ""); resp.Code != http.StatusOK {
		t.Fatalf("list with cleaned view filter: %d %s", resp.Code, resp.Body)
	}
}

func TestSavedViewsOwnerEditPreservesInaccessibleConfig(t *testing.T) {
	db := migratedSQLite(t)
	defs, err := loadDefinitionFile(t, savedViewLinesYAML)
	if err != nil {
		t.Fatal(err)
	}
	full := savedViewTestHandler(t, db, defs, "alice@example.test", true, "invoice_views.margin.read", "invoice_views.unit_price.read")
	restricted := savedViewTestHandler(t, db, defs, "alice@example.test", true)
	restrictedNoWrite := savedViewTestHandler(t, db, defs, "alice@example.test", false)
	base := AdminAPIPath + "/invoice_views/saved-views"

	created, createdBody := call(t, full, http.MethodPost, base, `{"name":"Margin view","shared":true,"config":{"filters":[{"field":"margin","op":"gt","value":"10"}],"sort":"-margin","columns":["title","margin"]}}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, createdBody)["id"].(string)

	// Alice lost margin read permission: her list view is sanitized.
	_, listBody := call(t, restricted, http.MethodGet, base, "")
	view := listBody["data"].([]any)[0].(map[string]any)
	cfg := view["config"].(map[string]any)
	if flts, _ := cfg["filters"].([]any); len(flts) != 0 {
		t.Fatalf("expected sanitized list for owner without margin: %v", cfg)
	}
	// Renaming with the sanitized config preserves the hidden margin rule,
	// sort and column in storage.
	body := `{"name":"Margin view renamed","shared":true,"config":{"filters":[],"sort":"","columns":["title"]}}`
	upd, _ := call(t, restricted, http.MethodPatch, base+"/"+id, body)
	if upd.Code != http.StatusOK {
		t.Fatalf("patch without margin: %d %s", upd.Code, upd.Body)
	}
	_, storedBody := call(t, full, http.MethodGet, base, "")
	stored := storedBody["data"].([]any)[0].(map[string]any)["config"].(map[string]any)
	flts, _ := stored["filters"].([]any)
	if len(flts) != 1 || flts[0].(map[string]any)["field"] != "margin" {
		t.Fatalf("hidden margin filter was deleted: %v", stored)
	}
	if sort, _ := stored["sort"].(string); sort != "-margin" {
		t.Fatalf("hidden margin sort was deleted: %q", sort)
	}
	cols, _ := stored["columns"].([]any)
	foundMargin := false
	for _, c := range cols {
		if c == "margin" {
			foundMargin = true
		}
	}
	if !foundMargin {
		t.Fatalf("hidden margin column was deleted: %v", stored["columns"])
	}
	// Losing write permission must not silently unshare an existing shared
	// view when its owner edits it (the client preserves activeView.shared).
	upd, _ = call(t, restrictedNoWrite, http.MethodPatch, base+"/"+id, `{"name":"Still shared","shared":true,"config":{"filters":[],"sort":"","columns":["title"]}}`)
	if upd.Code != http.StatusOK {
		t.Fatalf("owner without write editing shared view: %d %s", upd.Code, upd.Body)
	}
	_, storedBody = call(t, full, http.MethodGet, base, "")
	stored = storedBody["data"].([]any)[0].(map[string]any)["config"].(map[string]any)
	_ = stored
	shareView := storedBody["data"].([]any)[0].(map[string]any)
	if shareView["shared"] != true {
		t.Fatalf("shared view was silently made personal: %v", shareView)
	}
	// Creating a new shared view without write permission is still forbidden.
	if resp, _ := call(t, restrictedNoWrite, http.MethodPost, base, `{"name":"Nope","shared":true,"config":{}}`); resp.Code != http.StatusForbidden {
		t.Fatalf("shared create without write: got %d", resp.Code)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
