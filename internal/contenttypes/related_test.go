package contenttypes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

const relatedYAML = `id: customers
label: Customers
title_field: name
revisions: true
related_lists:
  - {id: invoices, label: Invoices, collection: invoices, field: customer}
fields:
  - {id: name, label: Name, kind: text, required: true}
`

const relatedInvoicesYAML = `id: invoices
label: Invoices
revisions: true
permissions: {read: invoices.read, write: invoices.write}
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: paid}
fields:
  - {id: customer, label: Customer, kind: relation, to: customers, required: true}
  - {id: amount, label: Amount, kind: number}
  - {id: status, label: Status, kind: select, options: [draft, paid]}
`

func TestRelatedListsValidateAgainstChildTypes(t *testing.T) {
	cases := map[string]string{
		"unknown child": `related_lists: [{id: x, label: X, collection: nope, field: customer}]
fields: [{id: name, label: Name, kind: text}]
`,
		"unknown field": `related_lists: [{id: x, label: X, collection: invoices, field: nope}]
fields: [{id: name, label: Name, kind: text}]
`,
		"field points elsewhere": `related_lists: [{id: x, label: X, collection: invoices, field: amount}]
fields: [{id: name, label: Name, kind: text}]
`,
		"duplicate list": `related_lists:
  - {id: x, label: X, collection: invoices, field: customer}
  - {id: x, label: X2, collection: invoices, field: customer}
fields: [{id: name, label: Name, kind: text}]
`,
	}
	for name, parent := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{"customers.yaml": "id: customers\nlabel: Customers\n" + parent, "invoices.yaml": relatedInvoicesYAML}
			for file, content := range files {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := LoadDir(dir); err == nil {
				t.Fatal("invalid related list was accepted")
			}
		})
	}
}

func TestRelatedListsThroughTheAdminAPI(t *testing.T) {
	service, types := newServiceFor(t, relatedYAML, relatedInvoicesYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	customers := AdminAPIPath + "/customers"
	invoices := AdminAPIPath + "/invoices"

	_, body := call(t, admin, http.MethodPost, customers, `{"name":"Ada"}`)
	customerID := data(t, body)["id"].(string)
	createdOther, otherBody := call(t, admin, http.MethodPost, customers, `{"name":"Grace"}`)
	if createdOther.Code != http.StatusCreated {
		t.Fatalf("second customer: %d %s", createdOther.Code, createdOther.Body)
	}
	otherID := data(t, otherBody)["id"].(string)

	var ids []string
	for _, amount := range []string{"10", "20", "30"} {
		created, payload := call(t, admin, http.MethodPost, invoices, `{"customer":"`+customerID+`","amount":`+amount+`}`)
		if created.Code != http.StatusCreated {
			t.Fatalf("create invoice: %d %s", created.Code, created.Body)
		}
		ids = append(ids, data(t, payload)["id"].(string))
	}
	if otherInvoice, otherPayload := call(t, admin, http.MethodPost, invoices, `{"customer":"`+otherID+`","amount":5}`); otherInvoice.Code != http.StatusCreated {
		t.Fatalf("second customer invoice: %d %s", otherInvoice.Code, otherInvoice.Body)
	} else {
		_ = otherPayload
	}

	tabs, tabsBody := call(t, admin, http.MethodGet, customers+"/"+customerID+"/related", "")
	if tabs.Code != http.StatusOK {
		t.Fatalf("tabs: %d %s", tabs.Code, tabs.Body)
	}
	list, _ := tabsBody["data"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["count"] != float64(3) || list[0].(map[string]any)["id"] != "invoices" {
		t.Fatalf("tabs = %v", tabsBody)
	}

	records, recordsBody := call(t, admin, http.MethodGet, customers+"/"+customerID+"/related/invoices?limit=2", "")
	if records.Code != http.StatusOK {
		t.Fatalf("records: %d %s", records.Code, records.Body)
	}
	page, _ := recordsBody["data"].([]any)
	if len(page) != 2 || recordsBody["metadata"].(map[string]any)["has_more"] != true {
		t.Fatalf("page = %v", recordsBody)
	}
	last, lastBody := call(t, admin, http.MethodGet, customers+"/"+customerID+"/related/invoices?limit=2&offset=2", "")
	if last.Code != http.StatusOK || len(lastBody["data"].([]any)) != 1 {
		t.Fatalf("last page: %d %s", last.Code, last.Body)
	}

	if missing, _ := call(t, admin, http.MethodGet, customers+"/"+customerID+"/related/nope", ""); missing.Code != http.StatusNotFound {
		t.Fatalf("unknown list: %d", missing.Code)
	}

	// A caller who may not read the child type sees no tab and gets 403.
	restricted := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Can: func(_ *http.Request, permission string) bool { return permission != "invoices.read" },
	})
	if tabs, tabsBody := call(t, restricted, http.MethodGet, customers+"/"+customerID+"/related", ""); tabs.Code != http.StatusOK || len(tabsBody["data"].([]any)) != 0 {
		t.Fatalf("restricted tabs: %d %s", tabs.Code, tabs.Body)
	}
	if denied, _ := call(t, restricted, http.MethodGet, customers+"/"+customerID+"/related/invoices", ""); denied.Code != http.StatusForbidden {
		t.Fatalf("restricted records: %d %s", denied.Code, denied.Body)
	}
	_ = ids
}

func TestRelatedListsRespectOwnerAccess(t *testing.T) {
	const yaml = `id: projects
label: Projects
related_lists: [{id: tasks, label: Tasks, collection: tasks, field: project}]
fields: [{id: name, label: Name, kind: text}]
`
	const tasks = `id: tasks
label: Tasks
access: {owner: email, all: tasks.read_all}
fields:
  - {id: project, label: Project, kind: relation, to: projects, required: true}
  - {id: email, label: Email, kind: text}
`
	service, types := newServiceFor(t, yaml, tasks)
	owner := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Subject: func(*http.Request) string { return "owner@example.test" }})
	other := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Subject: func(*http.Request) string { return "other@example.test" }})

	_, body := call(t, owner, http.MethodPost, AdminAPIPath+"/projects", `{"name":"P"}`)
	projectID := data(t, body)["id"].(string)
	for i := 0; i < 2; i++ {
		if created, payload := call(t, owner, http.MethodPost, AdminAPIPath+"/tasks", `{"project":"`+projectID+`","email":"ignored"}`); created.Code != http.StatusCreated {
			t.Fatalf("task: %d %s", created.Code, created.Body)
		} else {
			_ = payload
		}
	}

	_, tabs := call(t, owner, http.MethodGet, AdminAPIPath+"/projects/"+projectID+"/related", "")
	if tabs["data"].([]any)[0].(map[string]any)["count"] != float64(2) {
		t.Fatalf("owner count = %v", tabs)
	}
	_, otherTabs := call(t, other, http.MethodGet, AdminAPIPath+"/projects/"+projectID+"/related", "")
	if otherTabs["data"].([]any)[0].(map[string]any)["count"] != float64(0) {
		t.Fatalf("other count = %v", otherTabs)
	}
}

type stubActivity struct {
	entries []ActivityEntry
	total   int
}

func (s stubActivity) ListRecordActivity(_ context.Context, _ string, limit, offset int) ([]ActivityEntry, int, error) {
	if offset < 0 {
		offset = 0
	}
	if offset > len(s.entries) {
		offset = len(s.entries)
	}
	end := offset + limit
	if limit < 1 || end > len(s.entries) {
		end = len(s.entries)
	}
	return s.entries[offset:end], s.total, nil
}

func TestRecordActivityTimeline(t *testing.T) {
	service, types := newServiceFor(t, relatedYAML, relatedInvoicesYAML)
	audit := stubActivity{
		entries: []ActivityEntry{{Kind: "audit", ID: "a1", Action: "content.update", Actor: "bob@example.test", At: time.Now().UTC().Add(time.Minute), Changes: []ActivityChange{{Field: "name", From: "A", To: "B"}}}},
		total:   1,
	}
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Activity: audit, Actor: func(*http.Request) string { return "alice@example.test" }})
	base := AdminAPIPath + "/customers"
	_, created := call(t, admin, http.MethodPost, base, `{"name":"Ada"}`)
	id := data(t, created)["id"].(string)
	if updated, _ := call(t, admin, http.MethodPut, base+"/"+id, `{"name":"Ada Lovelace","version":1}`); updated.Code != http.StatusOK {
		t.Fatalf("update: %d %s", updated.Code, updated.Body)
	}

	response, body := call(t, admin, http.MethodGet, base+"/"+id+"/activity?limit=10", "")
	if response.Code != http.StatusOK {
		t.Fatalf("activity: %d %s", response.Code, response.Body)
	}
	entries, _ := body["data"].([]any)
	if len(entries) != 3 {
		t.Fatalf("entries = %v", body)
	}
	first := entries[0].(map[string]any)
	if first["kind"] != "audit" || first["actor"] != "bob@example.test" {
		t.Fatalf("audit should sort first: %v", first)
	}
	revisionEntry := entries[1].(map[string]any)
	if revisionEntry["kind"] != "revision" || revisionEntry["action"] != "updated" {
		t.Fatalf("revision entry: %v", revisionEntry)
	}
	changes := revisionEntry["changes"].([]any)
	change := changes[0].(map[string]any)
	if change["field"] != "name" || change["label"] != "Name" || change["to"] != "Ada Lovelace" || change["from"] != "Ada" {
		t.Fatalf("diff = %v", change)
	}
	last := entries[2].(map[string]any)
	if last["action"] != "created" {
		t.Fatalf("created entry: %v", last)
	}

	// Pagination.
	page, pageBody := call(t, admin, http.MethodGet, base+"/"+id+"/activity?limit=1&offset=1", "")
	if page.Code != http.StatusOK || len(pageBody["data"].([]any)) != 1 || pageBody["metadata"].(map[string]any)["has_more"] != true {
		t.Fatalf("page: %d %s", page.Code, page.Body)
	}
	if bad, _ := call(t, admin, http.MethodGet, base+"/"+id+"/activity?limit=500", ""); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad limit: %d", bad.Code)
	}
}

func TestActivityTimelineHidesUnreadableFields(t *testing.T) {
	const tickets = `id: tickets
label: Tickets
revisions: true
fields:
  - {id: title, label: Title, kind: text}
  - {id: secret, label: Secret, kind: text, read_permission: tickets.secret.read}
`
	service, types := newServiceFor(t, tickets)
	base := AdminAPIPath + "/tickets"
	full := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Can: func(*http.Request, string) bool { return true },
	})
	audit := stubActivity{
		entries: []ActivityEntry{{
			Kind: "audit", ID: "a1", Action: "content.update", At: time.Now().UTC().Add(-time.Minute),
			Changes: []ActivityChange{
				{Field: "secret", From: "old", To: "leaked"},
				{Field: "ghost", From: "x", To: "y"},
				{Field: "title", From: "A", To: "B"},
			},
		}},
		total: 1,
	}
	limited := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll, Activity: audit,
		Can: func(*http.Request, string) bool { return false },
	})

	created, body := call(t, full, http.MethodPost, base, `{"title":"A","secret":"old"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, body)["id"].(string)
	if updated, _ := call(t, full, http.MethodPut, base+"/"+id, `{"title":"B","secret":"new","version":1}`); updated.Code != http.StatusOK {
		t.Fatalf("update: %d %s", updated.Code, updated.Body)
	}

	response, body := call(t, limited, http.MethodGet, base+"/"+id+"/activity?limit=10", "")
	if response.Code != http.StatusOK {
		t.Fatalf("activity: %d %s", response.Code, response.Body)
	}
	seenAuditTitle, seenRevisionTitle := false, false
	for _, raw := range body["data"].([]any) {
		entry := raw.(map[string]any)
		changes, _ := entry["changes"].([]any)
		for _, rawChange := range changes {
			change := rawChange.(map[string]any)
			field, _ := change["field"].(string)
			if field != "title" {
				t.Fatalf("unreadable field leaked through %s entry: %v", entry["kind"], change)
			}
			if entry["kind"] == "audit" {
				seenAuditTitle = true
				if change["label"] != "Title" {
					t.Fatalf("audit change label = %v, want Title", change["label"])
				}
			} else {
				seenRevisionTitle = true
			}
		}
	}
	if !seenAuditTitle || !seenRevisionTitle {
		t.Fatalf("expected readable title changes on both paths: audit=%v revision=%v",
			seenAuditTitle, seenRevisionTitle)
	}
}

func TestActivityPaginationRefusesOffsetsPastTheFetchWindow(t *testing.T) {
	entries := make([]ActivityEntry, 150)
	now := time.Now().UTC()
	for i := range entries {
		entries[i] = ActivityEntry{
			Kind: "audit", ID: fmt.Sprintf("a%03d", i), Action: "content.update",
			At: now.Add(-time.Duration(i) * time.Second),
		}
	}
	service, types := newServiceFor(t, `id: customers
label: Customers
revisions: true
fields: [{id: name, label: Name, kind: text}]
`)
	admin := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Activity: stubActivity{entries: entries, total: len(entries)},
		Can:      func(*http.Request, string) bool { return true },
	})
	_, body := call(t, admin, http.MethodPost, AdminAPIPath+"/customers", `{"name":"Ada"}`)
	id := data(t, body)["id"].(string)
	base := AdminAPIPath + "/customers/" + id + "/activity"

	// Deep pages inside the window must still return rows, not an empty page
	// that claims more history.
	deep, deepBody := call(t, admin, http.MethodGet, base+"?limit=20&offset=120", "")
	if deep.Code != http.StatusOK {
		t.Fatalf("deep page: %d %s", deep.Code, deep.Body)
	}
	if rows := deepBody["data"].([]any); len(rows) != 20 {
		t.Fatalf("deep page rows = %d, want 20", len(rows))
	}
	if deepBody["metadata"].(map[string]any)["has_more"] != true {
		t.Fatalf("deep page should report more: %v", deepBody["metadata"])
	}

	// The final real page ends the timeline.
	last, lastBody := call(t, admin, http.MethodGet, base+"?limit=20&offset=140", "")
	if last.Code != http.StatusOK {
		t.Fatalf("last page: %d %s", last.Code, last.Body)
	}
	if rows := lastBody["data"].([]any); len(rows) != 11 {
		t.Fatalf("last page rows = %d, want 11", len(rows))
	}
	if lastBody["metadata"].(map[string]any)["has_more"] != false {
		t.Fatalf("last page should end the timeline: %v", lastBody["metadata"])
	}

	// Offsets past the fetch window are refused instead of looping forever.
	if bad, _ := call(t, admin, http.MethodGet, base+"?limit=20&offset=381", ""); bad.Code != http.StatusBadRequest {
		t.Fatalf("offset past fetch window = %d, want 400", bad.Code)
	}
}

func TestRelatedListsAreDerivedFromRelationFields(t *testing.T) {
	const customers = `id: customers
label: Customers
fields: [{id: name, label: Name, kind: text}]
`
	const invoices = `id: invoices
label: Invoices
fields:
  - {id: customer, label: Customer, kind: relation, to: customers, required: true}
  - {id: amount, label: Amount, kind: number}
  - {id: secret, label: Secret, kind: text, read_permission: invoices.secret}
`
	service, types := newServiceFor(t, customers, invoices)
	admin := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Can: func(_ *http.Request, permission string) bool { return permission != "invoices.secret" },
	})
	base := AdminAPIPath + "/customers"
	_, body := call(t, admin, http.MethodPost, base, `{"name":"Ada"}`)
	id := data(t, body)["id"].(string)
	if created, _ := call(t, admin, http.MethodPost, AdminAPIPath+"/invoices", `{"customer":"`+id+`","amount":10,"secret":"hidden"}`); created.Code != http.StatusCreated {
		t.Fatalf("invoice: %d %s", created.Code, created.Body)
	}

	// No related_lists declared: the relation field yields the tab.
	tabs, tabsBody := call(t, admin, http.MethodGet, base+"/"+id+"/related", "")
	if tabs.Code != http.StatusOK {
		t.Fatalf("tabs: %d %s", tabs.Code, tabs.Body)
	}
	list := tabsBody["data"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != "invoices" || list[0].(map[string]any)["field"] != "customer" {
		t.Fatalf("derived tab = %v", tabsBody)
	}
	records, recordsBody := call(t, admin, http.MethodGet, base+"/"+id+"/related/invoices", "")
	if records.Code != http.StatusOK {
		t.Fatalf("records: %d %s", records.Code, records.Body)
	}
	row := recordsBody["data"].([]any)[0].(map[string]any)
	if _, leaked := row["secret"]; leaked {
		t.Fatalf("read_permission field leaked: %v", row)
	}
	if row["amount"] != float64(10) {
		t.Fatalf("row = %v", row)
	}
}

func TestRelatedListsAreTenantScoped(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "tenant.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string]string{
		"customers.yaml": "id: customers\nlabel: Customers\nfields: [{id: name, label: Name, kind: text}]\n",
		"invoices.yaml":  "id: invoices\nlabel: Invoices\nfields: [{id: customer, label: Customer, kind: relation, to: customers, required: true}]\n",
	}
	for file, content := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	types, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := Schemas(types)
	if err != nil {
		t.Fatal(err)
	}
	scopeA, _ := tenant.NewScope("tenant_a", "tenant-a")
	scopeB, _ := tenant.NewScope("tenant_b", "tenant-b")
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, id := range []string{"tenant_a", "tenant_b"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO tenants (tenant_id, state, default_locale, timezone, created_at, updated_at) VALUES (?, 'active', 'en', 'UTC', ?, ?)`,
			id, now, now); err != nil {
			t.Fatal(err)
		}
	}
	store := sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	service := collections.Service{Repository: store}
	for _, scope := range []tenant.Scope{scopeA, scopeB} {
		if err := service.SyncSchemas(tenant.WithScope(ctx, scope), schemas); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct{ tenant, collection, id, data string }{
		{"tenant_a", "customers", "c1", `{"name":"A"}`},
		{"tenant_a", "invoices", "i1", `{"customer":"c1","amount":10}`},
		{"tenant_b", "customers", "c1", `{"name":"B"}`},
	}
	for _, row := range rows {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO hydro_collection_records (tenant_id, collection_id, id, data_json, version, created_at, updated_at) VALUES (?, ?, ?, ?, 1, ?, ?)`,
			row.tenant, row.collection, row.id, row.data, now, now); err != nil {
			t.Fatal(err)
		}
	}

	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	status := func(scope tenant.Scope) (int, int) {
		request := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/customers/c1/related", nil)
		request = request.WithContext(tenant.WithScope(request.Context(), scope))
		recorder := httptest.NewRecorder()
		admin.ServeHTTP(recorder, request)
		var body struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(recorder.Body.Bytes(), &body)
		if len(body.Data) != 1 {
			t.Fatalf("tabs = %s", recorder.Body)
		}
		count, _ := body.Data[0]["count"].(float64)
		return recorder.Code, int(count)
	}
	if code, count := status(scopeA); code != http.StatusOK || count != 1 {
		t.Fatalf("tenant A: %d count=%d", code, count)
	}
	if code, count := status(scopeB); code != http.StatusOK || count != 0 {
		t.Fatalf("tenant B saw another tenant's records: %d count=%d", code, count)
	}
}

func TestActivityTimelineIncludesStateChanges(t *testing.T) {
	service, types := newServiceFor(t, relatedYAML, relatedInvoicesYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }, Actor: func(*http.Request) string { return "alice@example.test" }})
	_, customer := call(t, admin, http.MethodPost, AdminAPIPath+"/customers", `{"name":"Ada"}`)
	customerID := data(t, customer)["id"].(string)
	_, invoice := call(t, admin, http.MethodPost, AdminAPIPath+"/invoices", `{"customer":"`+customerID+`","amount":10}`)
	invoiceID := data(t, invoice)["id"].(string)
	if moved, _ := call(t, admin, http.MethodPost, AdminAPIPath+"/invoices/"+invoiceID+"/state", `{"to":"paid","version":1}`); moved.Code != http.StatusOK {
		t.Fatalf("state: %d %s", moved.Code, moved.Body)
	}

	response, body := call(t, admin, http.MethodGet, AdminAPIPath+"/invoices/"+invoiceID+"/activity", "")
	if response.Code != http.StatusOK {
		t.Fatalf("activity: %d %s", response.Code, response.Body)
	}
	entries := body["data"].([]any)
	if len(entries) != 2 {
		t.Fatalf("entries = %v", entries)
	}
	stateEntry := entries[0].(map[string]any)
	if stateEntry["action"] != "state" || stateEntry["actor"] != "alice@example.test" {
		t.Fatalf("state entry = %v", stateEntry)
	}
	changes := stateEntry["changes"].([]any)
	change := changes[0].(map[string]any)
	if change["field"] != "status" || change["from"] != "draft" || change["to"] != "paid" || change["label"] != "Status" {
		t.Fatalf("state change = %v", change)
	}
	if entries[1].(map[string]any)["action"] != "created" {
		t.Fatalf("created entry = %v", entries[1])
	}
}
