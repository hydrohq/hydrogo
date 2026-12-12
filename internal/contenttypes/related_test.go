package contenttypes

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func (s stubActivity) ListRecordActivity(context.Context, string, int, int) ([]ActivityEntry, int, error) {
	return s.entries, s.total, nil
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
