package contenttypes

import (
	"net/http"
	"testing"
)

const salesYAML = `id: sales
label: Sales
access: {owner: owner, all: sales.all}
fields:
  - {id: stage, label: Stage, kind: select, options: [lead, won], filterable: true}
  - {id: owner, label: Owner, kind: text, filterable: true}
  - {id: note, label: Note, kind: text}
  - {id: closed_at, label: Closed At, kind: datetime, filterable: true}
  - {id: amount, label: Amount, kind: number, decimals: 2}
  - {id: margin, label: Margin, kind: number, decimals: 2, permission: sales.margin, filterable: true}
`

func TestAggregateAndFieldPermissions(t *testing.T) {
	service, types := newServiceFor(t, salesYAML)
	base := AdminAPIPath + "/sales"
	as := func(email string, perms ...string) http.Handler {
		return adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll,
			Subject: func(*http.Request) string { return email },
			Can: func(_ *http.Request, p string) bool {
				for _, x := range perms {
					if x == p {
						return true
					}
				}
				return false
			}})
	}
	boss := as("boss@x.test", "sales.all", "sales.margin")
	ann := as("ann@x.test")
	for _, body := range []string{
		`{"stage":"lead","owner":"ann@x.test","amount":0.1,"margin":1}`,
		`{"stage":"lead","owner":"ann@x.test","amount":0.2,"margin":2}`,
		`{"stage":"won","owner":"bob@x.test","amount":10.5,"margin":3}`,
	} {
		if r, _ := call(t, boss, http.MethodPost, base, body); r.Code != http.StatusCreated {
			t.Fatalf("seed: %d %s", r.Code, r.Body)
		}
	}
	_, body := call(t, boss, http.MethodGet, base+"/_aggregate?group_by=stage&sum=amount,margin", "")
	d := data(t, body)
	groups := d["groups"].([]any)
	lead := groups[0].(map[string]any)
	if lead["key"] != "lead" || lead["count"].(float64) != 2 || lead["sums"].(map[string]any)["amount"] != "0.30" {
		t.Fatalf("lead group = %v", lead)
	}
	if d["total"].(map[string]any)["sums"].(map[string]any)["amount"] != "10.80" {
		t.Fatalf("total = %v", d["total"])
	}
	// Ann only sees her own rows and never the margin.
	_, body = call(t, ann, http.MethodGet, base+"/_aggregate?sum=amount", "")
	if got := data(t, body)["total"].(map[string]any); got["count"].(float64) != 2 || got["sums"].(map[string]any)["amount"] != "0.30" {
		t.Fatalf("ann total = %v", got)
	}
	for _, path := range []string{"/_aggregate?sum=margin", "/_aggregate?group_by=margin", "?filter[margin]=1", "?sort=margin", "/_aggregate?sum=stage", "/_aggregate?group_by=amount"} {
		if r, _ := call(t, ann, http.MethodGet, base+path, ""); r.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", path, r.Code, r.Body)
		}
	}
	_, list := call(t, ann, http.MethodGet, base, "")
	for _, item := range list["data"].([]any) {
		if _, leaked := item.(map[string]any)["margin"]; leaked {
			t.Fatalf("margin leaked: %v", item)
		}
	}
	// Saving without the permission keeps the stored margin.
	id := list["data"].([]any)[0].(map[string]any)["id"].(string)
	if r, _ := call(t, ann, http.MethodPut, base+"/"+id, `{"stage":"won","owner":"x","amount":1,"margin":999}`); r.Code != http.StatusOK {
		t.Fatalf("save: %d %s", r.Code, r.Body)
	}
	_, one := call(t, boss, http.MethodGet, base+"/"+id, "")
	margin := data(t, one)["margin"].(float64)
	if margin == 999 || margin == 0 {
		t.Fatalf("margin after hidden write = %v", margin)
	}
}

func TestFieldPermissionIsChecked(t *testing.T) {
	d := Definition{ID: "x", Label: "X", Fields: []Field{{ID: "a", Label: "A", Kind: "text", Required: true, Permission: "x.a"}}}
	if d.Validate() == nil {
		t.Fatal("required field with permission accepted")
	}
}

func TestAdminAggregateEndpointHG19(t *testing.T) {
	service, types := newServiceFor(t, salesYAML)
	base := AdminAPIPath + "/sales"
	boss := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Subject: func(*http.Request) string { return "boss@x.test" },
		Can:     func(*http.Request, string) bool { return true },
	})

	for _, body := range []string{
		`{"stage":"lead","owner":"ann@x.test","note":"n1","closed_at":"2026-01-10T12:00:00Z","amount":0.1,"margin":1}`,
		`{"stage":"lead","owner":"ann@x.test","note":"n2","closed_at":"2026-01-20T12:00:00Z","amount":0.2,"margin":2}`,
		`{"stage":"won","owner":"bob@x.test","note":"n3","closed_at":"2026-02-05T12:00:00Z","amount":10.5,"margin":3}`,
	} {
		if r, _ := call(t, boss, http.MethodPost, base, body); r.Code != http.StatusCreated {
			t.Fatalf("seed: %d %s", r.Code, r.Body)
		}
	}

	// 1. /aggregate with count, sum, avg, min, max and 2 group_by fields
	res, body := call(t, boss, http.MethodGet, base+"/aggregate?group_by=stage,owner&metrics=count,sum:amount,avg:amount,min:amount,max:amount", "")
	if res.Code != http.StatusOK {
		t.Fatalf("/aggregate status = %d body = %s", res.Code, res.Body)
	}
	d := data(t, body)
	total := d["total"].(map[string]any)
	if total["count"].(float64) != 3 {
		t.Fatalf("total count = %v", total["count"])
	}
	if total["sums"].(map[string]any)["amount"] != "10.80" {
		t.Fatalf("total sum = %v", total["sums"])
	}
	if total["avgs"].(map[string]any)["amount"] != "3.60" {
		t.Fatalf("total avg = %v", total["avgs"])
	}
	if total["mins"].(map[string]any)["amount"] != "0.10" {
		t.Fatalf("total min = %v", total["mins"])
	}
	if total["maxs"].(map[string]any)["amount"] != "10.50" {
		t.Fatalf("total max = %v", total["maxs"])
	}
	groups := d["groups"].([]any)
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	first := groups[0].(map[string]any)
	keys := first["keys"].(map[string]any)
	if keys["stage"] != "lead" || keys["owner"] != "ann@x.test" {
		t.Fatalf("first keys = %v", keys)
	}
	if first["sums"].(map[string]any)["amount"] != "0.30" || first["avgs"].(map[string]any)["amount"] != "0.15" {
		t.Fatalf("first metrics = %v", first)
	}

	// 2. date_trunc on datetime field
	resTrunc, bodyTrunc := call(t, boss, http.MethodGet, base+"/aggregate?group_by=closed_at:month&metrics=count,sum:amount", "")
	if resTrunc.Code != http.StatusOK {
		t.Fatalf("date_trunc status = %d body = %s", resTrunc.Code, resTrunc.Body)
	}
	tGroups := data(t, bodyTrunc)["groups"].([]any)
	if len(tGroups) != 2 {
		t.Fatalf("expected 2 month groups, got %d", len(tGroups))
	}
	if tGroups[0].(map[string]any)["key"] != "2026-01-01" || tGroups[0].(map[string]any)["sums"].(map[string]any)["amount"] != "0.30" {
		t.Fatalf("month 1 = %v", tGroups[0])
	}

	// 3. Fail-closed whitelist checks (non-filterable, unknown, SQLi, >2 group_by, bad date_trunc)
	badPaths := []string{
		"/aggregate?group_by=note",                             // non-filterable
		"/aggregate?group_by=stage,owner,closed_at",            // >2 group_by
		"/aggregate?metrics=median:amount",                     // unsupported function
		"/aggregate?metrics=sum:unknown",                       // unknown field
		"/aggregate?metrics=sum(amount;DROP%20TABLE%20sales)",  // SQLi
		"/aggregate?group_by=stage&date_trunc=month",           // date_trunc on select
		"/aggregate?group_by=closed_at&date_trunc=microsecond", // bad unit
		"/aggregate?filter[note]=n1",                           // non-filterable filter
	}
	for _, p := range badPaths {
		if r, _ := call(t, boss, http.MethodGet, base+p, ""); r.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d (%s)", p, r.Code, r.Body)
		}
	}
}
