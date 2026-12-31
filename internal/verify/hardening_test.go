package verify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

func TestAuditProjectConfigWorkflowsAndI18N(t *testing.T) {
	dir := t.TempDir()
	ctDir := filepath.Join(dir, "content-types")
	wfDir := filepath.Join(dir, "workflows")
	dashDir := filepath.Join(dir, "dashboards")
	for _, d := range []string{ctDir, wfDir, dashDir} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	cfgYAML := `content_types_dir: content-types
workflows_dir: workflows
dashboards_dir: dashboards
i18n:
  enabled: true
  default_locale: en
  locales: [en, tr]
admin_app:
  dashboards:
    - id: exec
      title: Executive
      widgets:
        - {id: missing_field, type: kpi, title: Bad, collection: tickets, metric: count, field: nope}
`
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	ctYAML := `id: tickets
label: Tickets
labels: {en: Tickets}
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: status, label: Status, kind: select, options: [open, closed]}
states:
  field: status
  initial: open
  transitions:
    - {from: open, to: closed, style: danger, confirm: false}
conversions:
  - id: archive_ticket
    label: Archive
    target: tickets
    style: danger
`
	if err := os.WriteFile(filepath.Join(ctDir, "tickets.yaml"), []byte(ctYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	wfYAML := `id: notify_open
name: Notify Open
trigger:
  event: record.created
steps:
  - id: wait_step
    action: delay
    duration: 1m
`
	if err := os.WriteFile(filepath.Join(wfDir, "notify.yaml"), []byte(wfYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	rep, defs, err := AuditProject(ProjectOptions{ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 1 || rep.ContentTypes != 1 || rep.Dashboards != 1 {
		t.Fatalf("unexpected counts: %+v", rep)
	}
	rules := map[string]bool{}
	for _, f := range rep.Findings {
		rules[f.Rule] = true
	}
	for _, want := range []string{"dashboard.unknown_field", "ux.danger_without_confirm", "i18n.missing_label"} {
		if !rules[want] {
			t.Errorf("expected rule %q in %+v", want, rep.Findings)
		}
	}

	if loaded, err := LoadContentTypes(ctDir); err != nil || len(loaded) != 1 {
		t.Fatalf("LoadContentTypes = (%d, %v)", len(loaded), err)
	}

	// Missing config file returns error.
	if _, _, err := AuditProject(ProjectOptions{ConfigPath: filepath.Join(dir, "missing.yaml")}); err == nil {
		t.Fatal("expected error for missing config.yaml")
	}

	// Invalid YAML config returns error.
	badCfg := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(badCfg, []byte("i18n: [unclosed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := AuditProject(ProjectOptions{ConfigPath: badCfg}); err == nil {
		t.Fatal("expected error for invalid YAML config")
	}

	// Invalid content-type, workflow, and dashboard directories report errors.
	badCT := filepath.Join(dir, "bad-ct")
	badWF := filepath.Join(dir, "bad-wf")
	badDash := filepath.Join(dir, "bad-dash")
	for _, d := range []string{badCT, badWF, badDash} {
		_ = os.MkdirAll(d, 0o750)
	}
	_ = os.WriteFile(filepath.Join(badCT, "bad.yaml"), []byte("id: [broken"), 0o600)
	_ = os.WriteFile(filepath.Join(badWF, "bad.yaml"), []byte("id: [broken"), 0o600)
	_ = os.WriteFile(filepath.Join(badDash, "bad.yaml"), []byte("id: [broken"), 0o600)
	badRep, _, err := AuditProject(ProjectOptions{ContentTypesDir: badCT, WorkflowsDir: badWF, DashboardsDir: badDash})
	if err != nil {
		t.Fatal(err)
	}
	if badRep.Errors < 3 {
		t.Fatalf("expected >= 3 errors for broken dirs, got %+v", badRep)
	}
}

func TestRunLiveFullContractMatrix(t *testing.T) {
	var mu sync.Mutex
	records := map[string]map[string]map[string]any{}
	nextSeq := 0

	nextID := func(prefix string) string {
		nextSeq++
		return prefix + "-1"
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		authz := r.Header.Get("Authorization")
		role := "anon"
		switch authz {
		case "Bearer admin-tok":
			role = "admin"
		case "Bearer editor-tok":
			role = "editor"
		case "Bearer viewer-tok":
			role = "viewer"
		}

		// Public content endpoint.
		if strings.HasPrefix(r.URL.Path, "/api/v1/content/") {
			col := strings.TrimPrefix(r.URL.Path, "/api/v1/content/")
			if r.URL.Query().Get("sort") == "secret_note" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			list := make([]map[string]any, 0)
			for _, rec := range records[col] {
				cp := cloneMapAny(rec)
				delete(cp, "secret_note")
				list = append(list, cp)
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"data": list})
			return
		}

		// Admin content endpoints.
		rest := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/content/")
		parts := strings.Split(rest, "/")
		col := parts[0]

		if role == "anon" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		if r.Method == http.MethodGet && len(parts) == 1 {
			if col == "accounts" && role != "admin" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}

		if r.Method == http.MethodPost && len(parts) == 1 {
			if role == "viewer" || (col == "accounts" && role != "admin") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// Enforce required fields & types minimally.
			if col == "accounts" {
				name, ok := body["name"].(string)
				if !ok || name == "" {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if email, ok := body["email"].(string); !ok || !strings.Contains(email, "@") {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if phone, ok := body["phone"].(string); ok && !strings.HasPrefix(phone, "+") {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if site, ok := body["website"].(string); ok && !strings.HasPrefix(site, "https://") {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if rating, ok := body["rating"]; ok {
					num, isNum := rating.(float64)
					if !isNum || num < 1 || num > 5 {
						w.WriteHeader(http.StatusUnprocessableEntity)
						return
					}
				}
				if active, ok := body["active"]; ok {
					if _, isBool := active.(bool); !isBool {
						w.WriteHeader(http.StatusUnprocessableEntity)
						return
					}
				}
				if tier, ok := body["tier"].(string); ok && tier != "gold" && tier != "silver" {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if _, ok := body["phone"].(string); !ok {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if _, ok := body["website"].(string); !ok {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if _, ok := body["rating"]; !ok {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if score, ok := body["score"]; !ok {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				} else if num, isNum := score.(float64); !isNum || num < 1 || num > 5 {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if _, ok := body["active"]; !ok {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				if _, ok := body["tier"].(string); !ok {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				mu.Lock()
				if records[col] == nil {
					records[col] = map[string]map[string]any{}
				}
				for _, existing := range records[col] {
					if existing["email"] == body["email"] {
						mu.Unlock()
						w.WriteHeader(http.StatusConflict)
						return
					}
				}
				id := nextID(col)
				body["id"] = id
				body["version"] = 1
				body["status"] = "new"
				records[col][id] = body
				mu.Unlock()
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
				return
			}
			// Child collection "deals".
			if _, ok := body["account"].(string); !ok {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			if amt, ok := body["amount"]; !ok {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			} else if _, isNum := amt.(float64); !isNum {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			for _, reqKey := range []string{"due", "meeting", "items"} {
				if _, ok := body[reqKey]; !ok {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
			}
			id := nextID(col)
			body["id"] = id
			body["version"] = 1
			mu.Lock()
			if records[col] == nil {
				records[col] = map[string]map[string]any{}
			}
			records[col][id] = body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
			return
		}

		if r.Method == http.MethodGet && len(parts) == 2 {
			mu.Lock()
			rec, ok := records[col][parts[1]]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": rec})
			return
		}

		if r.Method == http.MethodPut && len(parts) == 2 {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if v, ok := body["version"].(float64); !ok || v == 0 {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}

		if r.Method == http.MethodPost && len(parts) == 3 && parts[2] == "state" {
			w.WriteHeader(http.StatusConflict)
			return
		}

		if r.Method == http.MethodPost && len(parts) == 4 && parts[2] == "actions" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	min1, max5 := 1.0, 5.0
	zero := 0
	defs := []contenttypes.Definition{
		{
			ID:             "deals",
			Label:          "Deals",
			Public:         true,
			RequireVersion: true,
			Fields: []contenttypes.Field{
				{ID: "account", Label: "Account", Kind: "relation", To: "accounts", Required: true},
				{ID: "amount", Label: "Amount", Kind: "number", Format: "currency", Required: true},
				{ID: "due", Label: "Due", Kind: "date", Required: true},
				{ID: "meeting", Label: "Meeting", Kind: "datetime", Required: true},
				{ID: "secret_note", Label: "Secret", Kind: "text", Private: true},
				{ID: "items", Label: "Items", Kind: "lines", Required: true, Fields: []contenttypes.Field{
					{ID: "sku", Label: "SKU", Kind: "text", Required: true},
					{ID: "qty", Label: "Qty", Kind: "number", Decimals: &zero, Required: true},
					{ID: "total", Label: "Total", Kind: "number"},
				}, TotalField: "total"},
			},
		},
		{
			ID:             "accounts",
			Label:          "Accounts",
			RequireVersion: true,
			Permissions:    contenttypes.Permissions{Read: "crm.accounts.read", Write: "crm.accounts.write"},
			Fields: []contenttypes.Field{
				{ID: "name", Label: "Name", Kind: "text", Required: true},
				{ID: "email", Label: "Email", Kind: "text", Format: "email", Required: true, Unique: true},
				{ID: "phone", Label: "Phone", Kind: "text", Format: "phone", Required: true},
				{ID: "website", Label: "Website", Kind: "text", Format: "url", Required: true},
				{ID: "rating", Label: "Rating", Kind: "number", Format: "rating", Required: true},
				{ID: "score", Label: "Score", Kind: "number", Min: &min1, Max: &max5, Required: true},
				{ID: "active", Label: "Active", Kind: "boolean", Required: true},
				{ID: "tier", Label: "Tier", Kind: "select", Options: []string{"gold", "silver"}, Required: true},
				{ID: "status", Label: "Status", Kind: "select", Options: []string{"new", "active", "closed"}},
			},
			States: &collections.StateMachine{
				Field:   "status",
				Initial: "new",
				Transitions: []collections.Transition{
					{From: "new", To: "active"},
				},
			},
			Actions: []contenttypes.Action{
				{ID: "ping", Label: "Ping", Scope: "record"},
			},
		},
	}

	rep := RunLive(defs, LiveOptions{
		BaseURL: srv.URL,
		Admin:   Session{Name: "admin", Bearer: "admin-tok"},
		Editor:  Session{Name: "editor", Bearer: "editor-tok"},
		Viewer:  Session{Name: "viewer", Bearer: "viewer-tok"},
		Anon:    Session{Name: "anon"},
	})
	if rep.Failed != 0 || rep.TotalCases < 30 {
		t.Fatalf("expected >=30 passing live cases and 0 failures, got total=%d passed=%d failed=%d failures=%+v",
			rep.TotalCases, rep.Passed, rep.Failed, rep.Failures)
	}
	// Verify cookie + CSRF header path in doJSON.
	cookieCode, _, err := doJSON(srv.Client(), http.MethodPost, srv.URL+"/api/v1/admin/content/deals", Session{
		Name: "cookie", CookieName: "hydro_session", CookieVal: "sess-1", CSRFToken: "csrf-1",
	}, map[string]any{}, nil)
	if err != nil || cookieCode != http.StatusUnauthorized {
		t.Fatalf("cookie doJSON = (%d, %v)", cookieCode, err)
	}
}
