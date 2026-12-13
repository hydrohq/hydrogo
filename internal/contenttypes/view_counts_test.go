package contenttypes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

const boardCountsYAML = `id: tickets
label: Tickets
title_field: subject
require_version: true
access:
  owner: owner
  all: ticket.all
views:
  tabs:
    - {id: open, label: Open, filter: "status=open"}
    - {id: mine, label: Mine, filter: "owner=@auth.id"}
    - {id: secret, label: Secret, filter: "severity=high"}
  kanban:
    id: board
    label: Board
    field: status
    title_field: subject
    columns: [open, doing, done]
fields:
  - {id: subject, label: Subject, kind: text, required: true}
  - {id: status, label: Status, kind: select, options: [open, doing, done], filterable: true}
  - {id: owner, label: Owner, kind: text}
  - {id: severity, label: Severity, kind: select, options: [low, high], filterable: true, read_permission: ticket.severity.read}
`

// countsFor calls the counts endpoint and decodes the tabs and columns. It is
// safe to call from several goroutines at once.
func countsFor(handler http.Handler, ctx context.Context) (map[string]int, map[string]int, string) {
	request := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/tickets/views/counts", nil)
	request = request.WithContext(ctx)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		return nil, nil, fmt.Sprintf("counts: %d %s", recorder.Code, recorder.Body)
	}
	var body struct {
		Data struct {
			Tabs   []viewTabCount    `json:"tabs"`
			Kanban []viewKanbanCount `json:"kanban"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		return nil, nil, err.Error()
	}
	tabs := make(map[string]int, len(body.Data.Tabs))
	for _, tab := range body.Data.Tabs {
		tabs[tab.ID] = tab.Count
	}
	kanban := make(map[string]int, len(body.Data.Kanban))
	for _, column := range body.Data.Kanban {
		kanban[column.Column] = column.Count
	}
	return tabs, kanban, ""
}

func boardCountsHandler(t *testing.T, can func(string) bool) (http.Handler, collections.Service, []Definition) {
	t.Helper()
	service, types := newServiceFor(t, boardCountsYAML)
	subject := "alice@example.com"
	handler := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Subject:   func(*http.Request) string { return subject },
		Can:       func(_ *http.Request, permission string) bool { return can(permission) },
	})
	return handler, service, types
}

func TestViewCountsFollowTabFiltersAndKanbanColumns(t *testing.T) {
	handler, service, _ := boardCountsHandler(t, func(permission string) bool {
		return permission == "ticket.all" || permission == "ticket.severity.read"
	})
	for _, record := range []map[string]any{
		{"subject": "A", "status": "open", "owner": "alice@example.com", "severity": "high"},
		{"subject": "B", "status": "open", "owner": "bob@example.com", "severity": "low"},
		{"subject": "C", "status": "doing", "owner": "alice@example.com", "severity": "high"},
		{"subject": "D", "status": "done", "owner": "alice@example.com"},
	} {
		if _, err := service.CreateRecord(context.Background(), "tickets", record); err != nil {
			t.Fatal(err)
		}
	}
	tabs, kanban, err := countsFor(handler, context.Background())
	if err != "" {
		t.Fatal(err)
	}
	if tabs["open"] != 2 || tabs["mine"] != 3 || tabs["secret"] != 2 {
		t.Fatalf("tabs=%v", tabs)
	}
	if kanban["open"] != 2 || kanban["doing"] != 1 || kanban["done"] != 1 {
		t.Fatalf("kanban=%v", kanban)
	}
}

func TestViewCountsHideTabsOverUnreadableFields(t *testing.T) {
	// The caller holds the type permission but not the severity read
	// permission, so the secret tab must not be counted or named.
	handler, service, _ := boardCountsHandler(t, func(permission string) bool { return permission == "ticket.all" })
	if _, err := service.CreateRecord(context.Background(), "tickets", map[string]any{
		"subject": "A", "status": "open", "owner": "alice@example.com", "severity": "high",
	}); err != nil {
		t.Fatal(err)
	}
	tabs, kanban, err := countsFor(handler, context.Background())
	if err != "" {
		t.Fatal(err)
	}
	if _, counted := tabs["secret"]; counted {
		t.Fatalf("a tab over an unreadable field was counted: %v", tabs)
	}
	if tabs["open"] != 1 || tabs["mine"] != 1 || kanban["open"] != 1 {
		t.Fatalf("tabs=%v kanban=%v", tabs, kanban)
	}
}

func TestViewCountsRespectOwnerRestriction(t *testing.T) {
	// ticket.all is not held: the caller only counts their own records.
	handler, service, _ := boardCountsHandler(t, func(permission string) bool { return permission == "ticket.severity.read" })
	for _, record := range []map[string]any{
		{"subject": "A", "status": "open", "owner": "alice@example.com", "severity": "high"},
		{"subject": "B", "status": "open", "owner": "bob@example.com", "severity": "high"},
		{"subject": "C", "status": "doing", "owner": "alice@example.com"},
	} {
		if _, err := service.CreateRecord(context.Background(), "tickets", record); err != nil {
			t.Fatal(err)
		}
	}
	tabs, kanban, err := countsFor(handler, context.Background())
	if err != "" {
		t.Fatal(err)
	}
	if tabs["open"] != 1 || tabs["mine"] != 2 || tabs["secret"] != 1 {
		t.Fatalf("tabs=%v", tabs)
	}
	if kanban["open"] != 1 || kanban["doing"] != 1 || kanban["done"] != 0 {
		t.Fatalf("kanban=%v", kanban)
	}
}

func TestViewCountsEveryCallerSeesOnlyTheirTenant(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "counts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tickets.yaml"), []byte(boardCountsYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	types, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := Schemas(types)
	if err != nil {
		t.Fatal(err)
	}
	scopeA, err := tenant.NewScope("tenant_a", "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	scopeB, err := tenant.NewScope("tenant_b", "tenant-b")
	if err != nil {
		t.Fatal(err)
	}
	now := "2026-12-13T00:00:00Z"
	for _, id := range []string{scopeA.TenantID, scopeB.TenantID} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO tenants (tenant_id, state, default_locale, timezone, created_at, updated_at) VALUES (?, 'active', 'en', 'UTC', ?, ?)`,
			id, now, now,
		); err != nil {
			t.Fatal(err)
		}
	}
	service := collections.Service{Repository: sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}}
	for _, scope := range []tenant.Scope{scopeA, scopeB} {
		if err := service.SyncSchemas(tenant.WithScope(ctx, scope), schemas); err != nil {
			t.Fatal(err)
		}
	}
	seed := map[string][]map[string]any{
		scopeA.TenantID: {
			{"subject": "A1", "status": "open", "owner": "alice@example.com"},
			{"subject": "A2", "status": "open", "owner": "alice@example.com"},
			{"subject": "A3", "status": "doing", "owner": "alice@example.com"},
		},
		scopeB.TenantID: {
			{"subject": "B1", "status": "open", "owner": "alice@example.com"},
			{"subject": "B2", "status": "doing", "owner": "alice@example.com"},
			{"subject": "B3", "status": "doing", "owner": "alice@example.com"},
			{"subject": "B4", "status": "done", "owner": "alice@example.com"},
			{"subject": "B5", "status": "done", "owner": "alice@example.com"},
		},
	}
	for _, scope := range []tenant.Scope{scopeA, scopeB} {
		for _, record := range seed[scope.TenantID] {
			if _, err := service.CreateRecord(tenant.WithScope(ctx, scope), "tickets", record); err != nil {
				t.Fatal(err)
			}
		}
	}
	handler := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Subject:   func(*http.Request) string { return "alice@example.com" },
		Can:       func(*http.Request, string) bool { return true },
	})

	want := map[string]map[string]int{
		scopeA.TenantID: {"open": 2, "doing": 1, "done": 0},
		scopeB.TenantID: {"open": 1, "doing": 2, "done": 2},
	}
	var wg sync.WaitGroup
	for _, scope := range []tenant.Scope{scopeA, scopeB} {
		for attempt := 0; attempt < 8; attempt++ {
			wg.Add(1)
			go func(scope tenant.Scope) {
				defer wg.Done()
				tabs, kanban, failure := countsFor(handler, tenant.WithScope(ctx, scope))
				if failure != "" {
					t.Errorf("%s: %s", scope.TenantID, failure)
					return
				}
				if tabs["open"] != want[scope.TenantID]["open"] || tabs["mine"] != len(seed[scope.TenantID]) {
					t.Errorf("%s tabs=%v", scope.TenantID, tabs)
				}
				for column, count := range want[scope.TenantID] {
					if kanban[column] != count {
						t.Errorf("%s kanban[%s]=%d, want %d", scope.TenantID, column, kanban[column], count)
					}
				}
			}(scope)
		}
	}
	wg.Wait()
}

func TestViewCountsOmitKanbanWithoutABoard(t *testing.T) {
	const tabsOnly = `id: notes
label: Notes
require_version: true
views:
  tabs:
    - {id: all, label: All, filter: "kind=note"}
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: kind, label: Kind, kind: select, options: [note], filterable: true}
`
	service, types := newServiceFor(t, tabsOnly)
	handler := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	if _, err := service.CreateRecord(context.Background(), "notes", map[string]any{"title": "n", "kind": "note"}); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/notes/views/counts", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("counts: %d %s", recorder.Code, recorder.Body)
	}
	if strings.Contains(recorder.Body.String(), `"kanban"`) {
		t.Fatalf("kanban leaked into a boardless type: %s", recorder.Body)
	}
}
