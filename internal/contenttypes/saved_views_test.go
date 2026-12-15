package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func TestSavedViewsCRUDPermissionsAndTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db := migratedSQLite(t)

	dec2 := 2
	def := Definition{
		ID:         "invoices",
		Label:      "Invoices",
		TitleField: "title",
		Drafts:     true,
		Fields: []Field{
			{ID: "title", Label: "Title", Kind: "text", Required: true, Filterable: true},
			{ID: "amount", Label: "Amount", Kind: "number", Decimals: &dec2, Filterable: true},
			{ID: "stage", Label: "Stage", Kind: "select", Options: []string{"open", "sent", "paid"}, Filterable: true},
			{ID: "margin", Label: "Margin", Kind: "number", Decimals: &dec2, Filterable: true, ReadPermission: "invoices.margin.read"},
		},
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("Definition.Validate: %v", err)
	}
	schemas, err := Schemas([]Definition{def})
	if err != nil {
		t.Fatal(err)
	}

	colStore := collectionstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	svc := collections.Service{Repository: colStore}
	scopeAlpha, _ := tenant.NewScope("tenant-alpha", "tenant-alpha")
	scopeBeta, _ := tenant.NewScope("tenant-beta", "tenant-beta")
	if err := svc.SyncSchemas(tenant.WithScope(ctx, scopeAlpha), schemas); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncSchemas(tenant.WithScope(ctx, scopeBeta), schemas); err != nil {
		t.Fatal(err)
	}

	viewStore := &SavedViewStore{DB: db, Dialect: database.SQLite, RequireTenantScope: true}

	makeHandler := func(actor string, canWrite bool, perms ...string) http.Handler {
		mux := adminMux(AdminAPI{
			Service:    svc,
			Types:      []Definition{def},
			SavedViews: viewStore,
			Actor:      func(*http.Request) string { return actor },
			Authorize:  func(_ *http.Request, write bool) bool { return !write || canWrite },
			Can: func(_ *http.Request, perm string) bool {
				for _, p := range perms {
					if p == perm {
						return true
					}
				}
				return false
			},
		})
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sc := scopeAlpha
			if r.Header.Get("X-Tenant") == "beta" {
				sc = scopeBeta
			}
			mux.ServeHTTP(w, r.WithContext(tenant.WithScope(r.Context(), sc)))
		})
	}

	alice := makeHandler("alice@example.test", true, "invoices.margin.read")
	bob := makeHandler("bob@example.test", true)
	viewer := makeHandler("viewer@example.test", false)

	base := AdminAPIPath + "/invoices/saved-views"

	// 1. Validation rejects restricted fields, non-filterable ops, empty names.
	for _, badBody := range []string{
		`{"name":"","config":{}}`,
		`{"name":"Bad field","config":{"filters":[{"field":"missing","op":"eq","value":"x"}]}}`,
		`{"name":"Bad op","config":{"filters":[{"field":"amount","op":"contains","value":"1"}]}}`,
		`{"name":"Restricted col","config":{"columns":["margin"]}}`,
		`{"name":"Restricted filter","config":{"filters":[{"field":"margin","op":"gt","value":"10"}]}}`,
	} {
		if resp, _ := call(t, bob, http.MethodPost, base, badBody); resp.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d %s", badBody, resp.Code, resp.Body)
		}
	}

	// 2. Read-only viewer cannot create shared views (403), but can create personal view (201).
	if resp, _ := call(t, viewer, http.MethodPost, base, `{"name":"Shared attempt","shared":true,"config":{}}`); resp.Code != http.StatusForbidden {
		t.Fatalf("viewer shared view: got %d %s", resp.Code, resp.Body)
	}
	vResp, vBody := call(t, viewer, http.MethodPost, base, `{"name":"My Drafts","shared":false,"config":{"status":"draft","columns":["title","stage"]}}`)
	if vResp.Code != http.StatusCreated || data(t, vBody)["name"] != "My Drafts" {
		t.Fatalf("viewer personal view: %d %s", vResp.Code, vResp.Body)
	}
	viewerViewID := data(t, vBody)["id"].(string)

	// 3. Alice creates one personal view and one shared view referencing margin (which Alice can read).
	pResp, _ := call(t, alice, http.MethodPost, base, `{"name":"Alice Private","shared":false,"config":{"filters":[{"field":"amount","op":"gt","value":"100"}]}}`)
	if pResp.Code != http.StatusCreated {
		t.Fatalf("alice private view: %d %s", pResp.Code, pResp.Body)
	}
	sResp, sBody := call(t, alice, http.MethodPost, base, `{"name":"Team Big Invoices","shared":true,"config":{"filters":[{"field":"amount","op":"gt","value":"200"},{"field":"margin","op":"gt","value":"10"}],"columns":["title","amount","margin"],"sort":"-amount"}}`)
	if sResp.Code != http.StatusCreated {
		t.Fatalf("alice shared view: %d %s", sResp.Code, sResp.Body)
	}
	sharedID := data(t, sBody)["id"].(string)

	// 4. Bob sees Alice's shared view (with restricted margin sanitized out), NOT Alice's private view.
	listResp, listBody := call(t, bob, http.MethodGet, base, "")
	if listResp.Code != http.StatusOK {
		t.Fatalf("bob list: %d %s", listResp.Code, listResp.Body)
	}
	views := listBody["data"].([]any)
	if len(views) != 1 {
		t.Fatalf("expected 1 visible view for bob, got %d: %v", len(views), views)
	}
	bobShared := views[0].(map[string]any)
	if bobShared["name"] != "Team Big Invoices" || bobShared["is_owner"] != false {
		t.Fatalf("unexpected shared view for bob: %v", bobShared)
	}
	cfg := bobShared["config"].(map[string]any)
	if cols := cfg["columns"].([]any); len(cols) != 2 {
		t.Fatalf("margin column should be stripped for bob, got %v", cols)
	}
	if flts := cfg["filters"].([]any); len(flts) != 1 {
		t.Fatalf("margin filter should be stripped for bob, got %v", flts)
	}

	// 5. Bob cannot update or delete Alice's shared view (404).
	if updOther, _ := call(t, bob, http.MethodPatch, base+"/"+sharedID, `{"name":"Hijack","shared":true,"config":{}}`); updOther.Code != http.StatusNotFound {
		t.Fatalf("bob update alice view: got %d", updOther.Code)
	}
	if delOther, _ := call(t, bob, http.MethodDelete, base+"/"+sharedID, ""); delOther.Code != http.StatusNotFound {
		t.Fatalf("bob delete alice view: got %d", delOther.Code)
	}

	// 6. Tenant isolation: same actor in beta tenant does not see alpha's shared view.
	betaReq := httptest.NewRequest(http.MethodGet, base, nil)
	betaReq.Header.Set("X-Tenant", "beta")
	betaRec := httptest.NewRecorder()
	bob.ServeHTTP(betaRec, betaReq)
	var betaBody map[string]any
	if err := json.Unmarshal(betaRec.Body.Bytes(), &betaBody); err != nil {
		t.Fatal(err)
	}
	if betaRec.Code != http.StatusOK || len(betaBody["data"].([]any)) != 0 {
		t.Fatalf("tenant isolation failed: %d %s", betaRec.Code, betaRec.Body.String())
	}

	// 7. Owner (viewer) updates and deletes her personal view.
	updResp, updBody := call(t, viewer, http.MethodPatch, base+"/"+viewerViewID, `{"name":"Renamed Drafts","shared":false,"config":{"status":"published","columns":["title","amount"]}}`)
	if updResp.Code != http.StatusOK || data(t, updBody)["name"] != "Renamed Drafts" {
		t.Fatalf("viewer update: %d %s", updResp.Code, updResp.Body)
	}
	if delResp, _ := call(t, viewer, http.MethodDelete, base+"/"+viewerViewID, ""); delResp.Code != http.StatusNoContent {
		t.Fatalf("viewer delete: %d %s", delResp.Code, delResp.Body)
	}
}
