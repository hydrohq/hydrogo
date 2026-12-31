package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
)

const patchLeadsYAML = `id: patch_leads
label: Leads
require_version: true
access:
  owner: owner
  all: crm.leads.all
states:
  field: stage
  initial: new
  transitions:
    - {from: new, to: qualified}
fields:
  - {id: name, label: Name, kind: text, required: true}
  - {id: owner, label: Owner, kind: text}
  - {id: email, label: Email, kind: text, format: email}
  - {id: phone, label: Phone, kind: text, format: phone}
  - {id: website, label: Website, kind: text, format: url}
  - {id: amount, label: Amount, kind: number, format: currency, currency: USD, decimals: 2}
  - {id: rating, label: Rating, kind: number, format: rating}
  - {id: due_date, label: Due Date, kind: date}
  - {id: qty, label: Qty, kind: number, decimals: 0}
  - {id: unit_price, label: Unit Price, kind: number, decimals: 2}
  - {id: line_total, label: Line Total, kind: number, decimals: 2, computed: "qty * unit_price"}
  - {id: stage, label: Stage, kind: select, options: [new, qualified]}
  - {id: vip_note, label: VIP Note, kind: text, write_permission: crm.vip.write}
  - {id: secret_margin, label: Secret Margin, kind: number, permission: crm.margin.access}
  - {id: locked_note, label: Locked Note, kind: text, read_only_when: "stage == 'qualified'"}
`

func newPatchAPI(t *testing.T) (AdminAPI, collections.Service, func(method, path, body string, perms map[string]bool, headers map[string]string) *httptest.ResponseRecorder) {
	t.Helper()
	db := migratedSQLite(t)
	var d Definition
	if err := yaml.Unmarshal([]byte(patchLeadsYAML), &d); err != nil {
		t.Fatal(err)
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	schemas, err := Schemas([]Definition{d})
	if err != nil {
		t.Fatal(err)
	}
	store := collectionstore.Store{DB: db, Dialect: database.SQLite}
	svc := collections.Service{Repository: store}
	if err := svc.SyncSchemas(context.Background(), schemas); err != nil {
		t.Fatal(err)
	}
	idem := NewIdempotencyStore(128)
	call := func(method, path, body string, perms map[string]bool, headers map[string]string) *httptest.ResponseRecorder {
		api := AdminAPI{
			Service:          svc,
			Types:            []Definition{d},
			WriteIdempotency: idem,
			Authorize:        func(*http.Request, bool) bool { return true },
			Actor:            func(*http.Request) string { return "sales@test.local" },
			Subject:          func(*http.Request) string { return "sales@test.local" },
			Can:              func(_ *http.Request, perm string) bool { return perms[perm] },
		}
		mux := http.NewServeMux()
		for _, rt := range api.Routes() {
			mux.Handle(rt.Pattern, rt.Handler)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	return AdminAPI{Service: svc, Types: []Definition{d}}, svc, call
}

func TestPatchRecordInlineEditAndSemanticValidation(t *testing.T) {
	_, svc, call := newPatchAPI(t)
	created, err := svc.CreateRecord(context.Background(), "patch_leads", map[string]any{
		"name":       "Acme Corp",
		"owner":      "sales@test.local",
		"email":      "ada@acme.example",
		"qty":        2,
		"unit_price": 15.5,
		"rating":     3,
	})
	if err != nil {
		t.Fatal(err)
	}

	path := AdminAPIPath + "/patch_leads/" + created.ID

	// Valid PATCH updates semantic fields, normalizes date, and recomputes line_total.
	w := call(http.MethodPatch, path, `{"fields":{"email":"ceo@acme.example","phone":"+15550101234","website":"https://acme.example","rating":5,"qty":3,"due_date":"2026-12-30"},"version":1}`, nil, map[string]string{"Idempotency-Key": "patch-1"})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data["email"] != "ceo@acme.example" || env.Data["rating"] != float64(5) || env.Data["line_total"] != float64(46.5) || env.Data["version"] != float64(2) {
		t.Fatalf("unexpected patched record: %+v", env.Data)
	}

	// Idempotent replay with same key returns same response without incrementing version.
	wReplay := call(http.MethodPatch, path, `{"fields":{"email":"ceo@acme.example","phone":"+15550101234","website":"https://acme.example","rating":5,"qty":3,"due_date":"2026-12-30"},"version":1}`, nil, map[string]string{"Idempotency-Key": "patch-1"})
	if wReplay.Code != http.StatusOK {
		t.Fatalf("expected 200 replay, got %d: %s", wReplay.Code, wReplay.Body.String())
	}

	// Idempotency key reuse with different payload returns 409.
	wConflictKey := call(http.MethodPatch, path, `{"fields":{"rating":4},"version":2}`, nil, map[string]string{"Idempotency-Key": "patch-1"})
	if wConflictKey.Code != http.StatusConflict {
		t.Fatalf("expected 409 idempotency conflict, got %d", wConflictKey.Code)
	}

	// Stale version returns 409.
	wStale := call(http.MethodPatch, path, `{"fields":{"rating":4},"version":1}`, nil, nil)
	if wStale.Code != http.StatusConflict {
		t.Fatalf("expected 409 stale version, got %d", wStale.Code)
	}

	// Missing version when require_version is true returns 409.
	wNoVer := call(http.MethodPatch, path, `{"fields":{"rating":4}}`, nil, nil)
	if wNoVer.Code != http.StatusConflict {
		t.Fatalf("expected 409 missing version, got %d", wNoVer.Code)
	}

	// Invalid email format rejected with 422.
	wBadEmail := call(http.MethodPatch, path, `{"fields":{"email":"not-an-email"},"version":2}`, nil, nil)
	if wBadEmail.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 invalid email, got %d: %s", wBadEmail.Code, wBadEmail.Body.String())
	}

	// Server-managed computed/state fields rejected with 400.
	for _, body := range []string{
		`{"fields":{"line_total":99},"version":2}`,
		`{"fields":{"stage":"qualified"},"version":2}`,
	} {
		wBad := call(http.MethodPatch, path, body, nil, nil)
		if wBad.Code != http.StatusBadRequest {
			t.Fatalf("body %s: expected 400, got %d: %s", body, wBad.Code, wBad.Body.String())
		}
	}

	// Unauthorized write_permission field rejected with 403.
	wPerm := call(http.MethodPatch, path, `{"fields":{"vip_note":"secret"},"version":2}`, map[string]bool{}, nil)
	if wPerm.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", wPerm.Code)
	}
	wPermOK := call(http.MethodPatch, path, `{"fields":{"vip_note":"approved"},"version":2}`, map[string]bool{"crm.vip.write": true}, nil)
	if wPermOK.Code != http.StatusOK {
		t.Fatalf("expected 200 with permission, got %d: %s", wPermOK.Code, wPermOK.Body.String())
	}

	// Transition to qualified locks locked_note via read_only_when.
	wState := call(http.MethodPost, path+"/state", `{"to":"qualified","version":3}`, nil, nil)
	if wState.Code != http.StatusOK {
		t.Fatalf("expected 200 state transition, got %d: %s", wState.Code, wState.Body.String())
	}
	wLocked := call(http.MethodPatch, path, `{"fields":{"locked_note":"blocked"},"version":4}`, nil, nil)
	if wLocked.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 read_only_when lock, got %d: %s", wLocked.Code, wLocked.Body.String())
	}

	// Field-level permission rejects PATCH when caller lacks f.Permission.
	wSecret := call(http.MethodPatch, path, `{"fields":{"secret_margin":42},"version":4}`, nil, nil)
	if wSecret.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for field permission, got %d: %s", wSecret.Code, wSecret.Body.String())
	}

	// Restricted caller cannot transfer Access.Owner via PATCH or _bulk-update.
	wOwner := call(http.MethodPatch, path, `{"fields":{"owner":"other@test.local"},"version":4}`, nil, nil)
	if wOwner.Code != http.StatusOK {
		t.Fatalf("expected 200 owner-preserved patch, got %d: %s", wOwner.Code, wOwner.Body.String())
	}
	var ownerEnv struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(wOwner.Body.Bytes(), &ownerEnv); err != nil {
		t.Fatal(err)
	}
	if ownerEnv.Data["owner"] != "sales@test.local" {
		t.Fatalf("expected owner to stay sales@test.local, got %v", ownerEnv.Data["owner"])
	}
	wBulkOwner := call(http.MethodPost, AdminAPIPath+"/patch_leads/_bulk-update", `{"ids":["`+created.ID+`"],"versions":{"`+created.ID+`":5},"fields":{"owner":"other@test.local"}}`, nil, nil)
	if wBulkOwner.Code != http.StatusOK {
		t.Fatalf("expected 200 owner-preserved bulk update, got %d: %s", wBulkOwner.Code, wBulkOwner.Body.String())
	}
	afterBulk, err := svc.GetRecord(context.Background(), "patch_leads", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterBulk.Data["owner"] != "sales@test.local" {
		t.Fatalf("expected bulk update owner to stay sales@test.local, got %v", afterBulk.Data["owner"])
	}
}
