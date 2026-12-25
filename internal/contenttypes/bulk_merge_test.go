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

const bmCustomersYAML = `id: bm_customers
label: Customers
rules:
  - assert: "score >= 0"
    message: "Score must be non-negative"
fields:
  - {id: name, label: Name, kind: text, required: true}
  - {id: phone, label: Phone, kind: text}
  - {id: tier, label: Tier, kind: select, options: [lead, standard, vip]}
  - {id: score, label: Score, kind: number, decimals: 0}
  - {id: internal_grade, label: Internal Grade, kind: text, write_permission: crm.grade.write}
`

const bmDealsYAML = `id: bm_deals
label: Deals
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: customer, label: Customer, kind: relation, to: bm_customers, required: true}
`

const bmCampaignsYAML = `id: bm_campaigns
label: Campaigns
fields:
  - {id: name, label: Name, kind: text, required: true}
  - {id: customers, label: Customers, kind: relation, to: bm_customers, many: true}
`

func newBulkMergeAPI(t *testing.T) (AdminAPI, collections.Service, func(method, path, body string, perms map[string]bool) *httptest.ResponseRecorder) {
	t.Helper()
	db := migratedSQLite(t)
	var types []Definition
	for _, raw := range []string{bmCustomersYAML, bmDealsYAML, bmCampaignsYAML} {
		var d Definition
		if err := yaml.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		types = append(types, d)
	}
	schemas, err := Schemas(types)
	if err != nil {
		t.Fatal(err)
	}
	store := collectionstore.Store{DB: db, Dialect: database.SQLite}
	svc := collections.Service{Repository: store}
	if err := svc.SyncSchemas(context.Background(), schemas); err != nil {
		t.Fatal(err)
	}
	base := AdminAPI{Service: svc, Types: types}
	call := func(method, path, body string, perms map[string]bool) *httptest.ResponseRecorder {
		api := AdminAPI{
			Service:   svc,
			Types:     types,
			Authorize: func(*http.Request, bool) bool { return true },
			Actor:     func(*http.Request) string { return "ops@test.local" },
			Can: func(_ *http.Request, perm string) bool {
				if perms == nil {
					return true
				}
				return perms[perm]
			},
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		adminMux(api).ServeHTTP(w, req)
		return w
	}
	return base, svc, call
}

func TestBulkUpdateAtomicPermissionsAndRules(t *testing.T) {
	_, svc, call := newBulkMergeAPI(t)

	c1, err := svc.CreateRecord(context.Background(), "bm_customers", map[string]any{"name": "Alpha", "tier": "lead", "score": 10})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := svc.CreateRecord(context.Background(), "bm_customers", map[string]any{"name": "Beta", "tier": "standard", "score": 20})
	if err != nil {
		t.Fatal(err)
	}

	// Bulk update tier -> vip succeeds and preserves name & score
	body := `{"ids":["` + c1.ID + `","` + c2.ID + `"],"fields":{"tier":"vip"},"versions":{"` + c1.ID + `":1,"` + c2.ID + `":1}}`
	w := call(http.MethodPost, "/api/v1/admin/content/bm_customers/_bulk-update", body, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("bulk-update: want 200 got %d: %s", w.Code, w.Body.String())
	}
	r1, _ := svc.GetRecord(context.Background(), "bm_customers", c1.ID)
	r2, _ := svc.GetRecord(context.Background(), "bm_customers", c2.ID)
	if r1.Data["tier"] != "vip" || r1.Data["name"] != "Alpha" || r2.Data["tier"] != "vip" || r2.Data["name"] != "Beta" {
		t.Fatalf("unexpected updated records: %+v / %+v", r1.Data, r2.Data)
	}

	// Field write_permission denied -> 403
	noGrade := map[string]bool{"admin.content.read": true, "admin.content.write": true}
	w = call(http.MethodPost, "/api/v1/admin/content/bm_customers/_bulk-update", `{"ids":["`+c1.ID+`"],"fields":{"internal_grade":"A"}}`, noGrade)
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing write_permission: want 403 got %d", w.Code)
	}

	// Rule violation (score < 0) -> 422 and atomic rollback
	w = call(http.MethodPost, "/api/v1/admin/content/bm_customers/_bulk-update", `{"ids":["`+c1.ID+`","`+c2.ID+`"],"fields":{"score":-5}}`, nil)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("rule violation: want 422 got %d: %s", w.Code, w.Body.String())
	}

	// Version conflict -> 409
	w = call(http.MethodPost, "/api/v1/admin/content/bm_customers/_bulk-update", `{"ids":["`+c1.ID+`"],"fields":{"tier":"lead"},"versions":{"`+c1.ID+`":1}}`, nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("stale version: want 409 got %d", w.Code)
	}
}

func TestRecordMergeRepointsSingleAndManyRelations(t *testing.T) {
	_, svc, call := newBulkMergeAPI(t)

	primary, err := svc.CreateRecord(context.Background(), "bm_customers", map[string]any{"name": "Acme Inc", "tier": "vip", "score": 50})
	if err != nil {
		t.Fatal(err)
	}
	dup, err := svc.CreateRecord(context.Background(), "bm_customers", map[string]any{"name": "Acme Duplicate", "phone": "+905551112233", "tier": "lead", "score": 10})
	if err != nil {
		t.Fatal(err)
	}
	deal, err := svc.CreateRecord(context.Background(), "bm_deals", map[string]any{"title": "Annual Contract", "customer": dup.ID})
	if err != nil {
		t.Fatal(err)
	}
	campaign, err := svc.CreateRecord(context.Background(), "bm_campaigns", map[string]any{"name": "Q4 Mailer", "customers": []any{primary.ID, dup.ID}})
	if err != nil {
		t.Fatal(err)
	}

	// Merge dup into primary, keeping dup's phone on primary
	mergeBody := `{"primary_id":"` + primary.ID + `","secondary_ids":["` + dup.ID + `"],"primary_version":1,"fields":{"phone":"+905551112233"}}`
	w := call(http.MethodPost, "/api/v1/admin/content/bm_customers/_merge", mergeBody, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("merge: want 200 got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Data map[string]any `json:"data"`
		Meta map[string]any `json:"meta"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Data["phone"] != "+905551112233" || resp.Data["name"] != "Acme Inc" {
		t.Fatalf("unexpected merged primary: %+v", resp.Data)
	}

	// Duplicate must be deleted
	if _, err := svc.GetRecord(context.Background(), "bm_customers", dup.ID); err == nil {
		t.Fatalf("expected secondary record %s to be deleted", dup.ID)
	}

	// Deal single relation repointed to primary
	reDeal, err := svc.GetRecord(context.Background(), "bm_deals", deal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reDeal.Data["customer"] != primary.ID {
		t.Fatalf("deal.customer: want %s got %v", primary.ID, reDeal.Data["customer"])
	}

	// Campaign many relation repointed AND deduplicated
	reCamp, err := svc.GetRecord(context.Background(), "bm_campaigns", campaign.ID)
	if err != nil {
		t.Fatal(err)
	}
	custList := reCamp.Data["customers"].([]any)
	if len(custList) != 1 || custList[0] != primary.ID {
		t.Fatalf("campaign.customers should be deduplicated to [%s], got %v", primary.ID, custList)
	}
}
