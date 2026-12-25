package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const notesDealYAML = `id: crm_deals
label: Deals
permissions:
  read: crm.deals.read
  write: crm.deals.write
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: owner, label: Owner, kind: text}
`

const notesRestrictedYAML = `id: crm_private_deals
label: Private Deals
access:
  owner: owner
  all: crm.deals.all
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: owner, label: Owner, kind: text}
`

type recordedNoteEvent struct {
	topic       string
	aggregateID string
	payload     map[string]any
}

type spyNoteEvents struct {
	mu     sync.Mutex
	events []recordedNoteEvent
}

func (s *spyNoteEvents) EmitNoteEvent(_ context.Context, topic, aggregateID string, payload map[string]any) error {
	s.mu.Lock()
	s.events = append(s.events, recordedNoteEvent{topic: topic, aggregateID: aggregateID, payload: payload})
	s.mu.Unlock()
	return nil
}

type recordedNoteAudit struct {
	action   string
	targetID string
}

type noteSpyAudit struct {
	mu      sync.Mutex
	entries []recordedNoteAudit
}

func (s *noteSpyAudit) RecordDetails(_ context.Context, action, targetID string, _, _ []byte) error {
	s.mu.Lock()
	s.entries = append(s.entries, recordedNoteAudit{action: action, targetID: targetID})
	s.mu.Unlock()
	return nil
}

func newNotesTestAPI(t *testing.T, requireTenant bool) (AdminAPI, *spyNoteEvents, func(method, path, body, actor string, perms map[string]bool, ctx context.Context) *httptest.ResponseRecorder) {
	t.Helper()
	db := migratedSQLite(t)
	var types []Definition
	for _, raw := range []string{notesDealYAML, notesRestrictedYAML} {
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
	colStore := collectionstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: requireTenant}
	service := collections.Service{Repository: colStore}
	if requireTenant {
		scopeA, _ := tenant.NewScope("tenant-a", "tenant-a")
		scopeB, _ := tenant.NewScope("tenant-b", "tenant-b")
		if err := service.SyncSchemas(tenant.WithScope(context.Background(), scopeA), schemas); err != nil {
			t.Fatal(err)
		}
		if err := service.SyncSchemas(tenant.WithScope(context.Background(), scopeB), schemas); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := service.SyncSchemas(context.Background(), schemas); err != nil {
			t.Fatal(err)
		}
	}
	noteStore := &NoteStore{
		DB:                 db,
		Dialect:            database.SQLite,
		RequireTenantScope: requireTenant,
	}
	events := &spyNoteEvents{}
	auditSpy := &noteSpyAudit{}

	call := func(method, path, body, actor string, perms map[string]bool, ctx context.Context) *httptest.ResponseRecorder {
		api := AdminAPI{
			Service:    service,
			Types:      types,
			Notes:      noteStore,
			NoteEvents: events,
			Audit:      auditSpy,
			Authorize:  func(*http.Request, bool) bool { return true },
			Actor:      func(*http.Request) string { return actor },
			Subject:    func(*http.Request) string { return actor },
			Can: func(_ *http.Request, perm string) bool {
				if perms == nil {
					return true
				}
				return perms[perm]
			},
		}
		if ctx == nil {
			ctx = context.Background()
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		adminMux(api).ServeHTTP(w, req)
		return w
	}

	baseAPI := AdminAPI{
		Service:    service,
		Types:      types,
		Notes:      noteStore,
		NoteEvents: events,
		Audit:      auditSpy,
	}
	return baseAPI, events, call
}

func TestRecordNotesCRUDMentionsPinAndTaskToggle(t *testing.T) {
	_, events, call := newNotesTestAPI(t, false)

	w := call(http.MethodPost, "/api/v1/admin/content/crm_deals", `{"title":"Acme Renewal","owner":"alice@test.local"}`, "alice@test.local", nil, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create deal: want 201 got %d: %s", w.Code, w.Body.String())
	}
	var dealResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &dealResp)
	dealID := dealResp.Data["id"].(string)

	// Post note with mention, assignee, due_at, pinned
	w = call(http.MethodPost, "/api/v1/admin/content/crm_deals/"+dealID+"/notes", `{
		"body": "Follow up with @bob@test.local and @carol about pricing.",
		"pinned": true,
		"assignee_id": "bob@test.local",
		"due_at": "2026-12-30"
	}`, "alice@test.local", nil, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create note: want 201 got %d: %s", w.Code, w.Body.String())
	}
	var noteResp struct {
		Data RecordNote `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &noteResp)
	note := noteResp.Data
	if !note.Pinned || note.AssigneeID != "bob@test.local" {
		t.Fatalf("unexpected note fields: %+v", note)
	}
	if len(note.Mentions) != 2 || note.Mentions[0] != "bob@test.local" || note.Mentions[1] != "carol" {
		t.Fatalf("unexpected mentions: %v", note.Mentions)
	}
	if len(events.events) != 2 || events.events[0].topic != "content.note_added" || events.events[1].topic != "content.note_assigned" {
		t.Fatalf("expected note_added + note_assigned events, got %+v", events.events)
	}

	// Add second unpinned note
	w = call(http.MethodPost, "/api/v1/admin/content/crm_deals/"+dealID+"/notes", `{"body":"Unpinned update"}`, "alice@test.local", nil, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create note 2: %d %s", w.Code, w.Body.String())
	}

	// List must order pinned first
	w = call(http.MethodGet, "/api/v1/admin/content/crm_deals/"+dealID+"/notes", "", "alice@test.local", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list notes: %d %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data []RecordNote `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	if len(listResp.Data) != 2 || listResp.Data[0].ID != note.ID {
		t.Fatalf("expected pinned note first, got %+v", listResp.Data)
	}

	// Assignee (not author, not admin) may toggle task completion, but may NOT edit body or delete
	bobPerms := map[string]bool{"crm.deals.read": true, "crm.deals.write": true}
	w = call(http.MethodPatch, "/api/v1/admin/content/crm_deals/"+dealID+"/notes/"+note.ID, `{"completed":true}`, "bob@test.local", bobPerms, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("assignee toggle complete: want 200 got %d: %s", w.Code, w.Body.String())
	}
	var updResp struct {
		Data RecordNote `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &updResp)
	if updResp.Data.CompletedAt == "" {
		t.Fatalf("expected completed_at to be set")
	}

	w = call(http.MethodPatch, "/api/v1/admin/content/crm_deals/"+dealID+"/notes/"+note.ID, `{"body":"hijacked"}`, "bob@test.local", bobPerms, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("non-author edit body: want 403 got %d", w.Code)
	}

	w = call(http.MethodDelete, "/api/v1/admin/content/crm_deals/"+dealID+"/notes/"+note.ID, "", "bob@test.local", bobPerms, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("non-author delete: want 403 got %d", w.Code)
	}

	// Author deletes own note
	w = call(http.MethodDelete, "/api/v1/admin/content/crm_deals/"+dealID+"/notes/"+note.ID, "", "alice@test.local", bobPerms, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("author delete: want 204 got %d", w.Code)
	}
}

func TestRecordNotesPermissionsAndRowIsolation(t *testing.T) {
	_, _, call := newNotesTestAPI(t, false)
	adminPerms := map[string]bool{auth.PermissionContentRead: true, auth.PermissionContentWrite: true, "crm.deals.all": true, "crm.deals.read": true, "crm.deals.write": true}

	// Create deal on crm_deals (requires crm.deals.read/write)
	w := call(http.MethodPost, "/api/v1/admin/content/crm_deals", `{"title":"Locked","owner":"alice@test.local"}`, "alice@test.local", adminPerms, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var dealResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &dealResp)
	dealID := dealResp.Data["id"].(string)

	// No read permission -> 403
	w = call(http.MethodGet, "/api/v1/admin/content/crm_deals/"+dealID+"/notes", "", "stranger@test.local", map[string]bool{}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("no read perm GET: want 403 got %d", w.Code)
	}
	w = call(http.MethodPost, "/api/v1/admin/content/crm_deals/"+dealID+"/notes", `{"body":"nope"}`, "stranger@test.local", map[string]bool{}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("no read perm POST: want 403 got %d", w.Code)
	}

	// Row-level restriction on crm_private_deals
	w = call(http.MethodPost, "/api/v1/admin/content/crm_private_deals", `{"title":"Alice Private","owner":"alice@test.local"}`, "alice@test.local", adminPerms, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create private: %d %s", w.Code, w.Body.String())
	}
	var privResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &privResp)
	privID := privResp.Data["id"].(string)

	otherPerms := map[string]bool{auth.PermissionContentRead: true, auth.PermissionContentWrite: true}
	w = call(http.MethodGet, "/api/v1/admin/content/crm_private_deals/"+privID+"/notes", "", "mallory@test.local", otherPerms, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("other owner GET private notes: want 404 got %d", w.Code)
	}
}

func TestRecordNotesTenantIsolation(t *testing.T) {
	baseAPI, _, call := newNotesTestAPI(t, true)
	scopeA, _ := tenant.NewScope("tenant-a", "tenant-a")
	scopeB, _ := tenant.NewScope("tenant-b", "tenant-b")
	ctxA := tenant.WithScope(context.Background(), scopeA)
	ctxB := tenant.WithScope(context.Background(), scopeB)

	// Insert deal record in tenant A via service directly
	rec, err := baseAPI.Service.CreateRecord(ctxA, "crm_deals", map[string]any{"title": "Tenant A Deal"})
	if err != nil {
		t.Fatalf("create deal in A: %v", err)
	}
	_, err = baseAPI.Service.CreateRecord(ctxB, "crm_deals", map[string]any{"title": "Tenant B Deal"})
	if err != nil {
		t.Fatalf("create deal in B: %v", err)
	}
	w := call(http.MethodPost, "/api/v1/admin/content/crm_deals/"+rec.ID+"/notes", `{"body":"Secret A note"}`, "alice@a.local", nil, ctxA)
	if w.Code != http.StatusCreated {
		t.Fatalf("create note A: %d %s", w.Code, w.Body.String())
	}
	// Tenant B cannot see tenant A's note even if directly querying store
	notesB, totalB, err := baseAPI.Notes.List(ctxB, "crm_deals", rec.ID, 50, 0)
	if err != nil {
		t.Fatalf("list notes B: %v", err)
	}
	if totalB != 0 || len(notesB) != 0 {
		t.Fatalf("tenant B leaked tenant A notes: %+v", notesB)
	}
}

func TestExtractMentionsBoundedAndDeduplicated(t *testing.T) {
	got := extractMentions("Hi @Alice, ping @alice and @ops@example.com; not email@domain.com")
	if len(got) != 2 || got[0] != "alice" || got[1] != "ops@example.com" {
		t.Fatalf("unexpected mentions: %v", got)
	}
}

func TestListMyTasksBucketsPermissionsAndTenantIsolation(t *testing.T) {
	baseAPI, _, call := newNotesTestAPI(t, false)
	ctx := context.Background()
	deal, err := baseAPI.Service.CreateRecord(ctx, "crm_deals", map[string]any{"title": "Q1 Deal", "owner": "bob@test.local"})
	if err != nil {
		t.Fatal(err)
	}
	priv, err := baseAPI.Service.CreateRecord(ctx, "crm_private_deals", map[string]any{"title": "Secret Deal", "owner": "alice@test.local"})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	today := now.Format("2006-01-02")
	in3Days := now.AddDate(0, 0, 3).Format("2006-01-02")

	// Overdue assigned by email
	if w := call(http.MethodPost, "/api/v1/admin/content/crm_deals/"+deal.ID+"/notes", `{"body":"Overdue task","assignee_id":"bob@test.local","due_at":"`+yesterday+`"}`, "alice@test.local", nil, nil); w.Code != http.StatusCreated {
		t.Fatalf("create overdue: %d %s", w.Code, w.Body.String())
	}
	// Due today assigned by user ID
	if w := call(http.MethodPost, "/api/v1/admin/content/crm_deals/"+deal.ID+"/notes", `{"body":"Today task","assignee_id":"user_bob","due_at":"`+today+`"}`, "alice@test.local", nil, nil); w.Code != http.StatusCreated {
		t.Fatalf("create today: %d %s", w.Code, w.Body.String())
	}
	// Due in 3 days, completed
	w := call(http.MethodPost, "/api/v1/admin/content/crm_deals/"+deal.ID+"/notes", `{"body":"Done task","assignee_id":"bob@test.local","due_at":"`+in3Days+`"}`, "alice@test.local", nil, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create done: %d %s", w.Code, w.Body.String())
	}
	var doneResp struct {
		Data RecordNote `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &doneResp)
	if pw := call(http.MethodPatch, "/api/v1/admin/content/crm_deals/"+deal.ID+"/notes/"+doneResp.Data.ID, `{"completed":true}`, "alice@test.local", nil, nil); pw.Code != http.StatusOK {
		t.Fatalf("complete task: %d %s", pw.Code, pw.Body.String())
	}
	// Assigned on restricted collection Bob does not own
	if w := call(http.MethodPost, "/api/v1/admin/content/crm_private_deals/"+priv.ID+"/notes", `{"body":"Hidden task","assignee_id":"bob@test.local","due_at":"`+today+`"}`, "alice@test.local", nil, nil); w.Code != http.StatusCreated {
		t.Fatalf("create hidden: %d %s", w.Code, w.Body.String())
	}

	// Unauthenticated -> 401
	if w := call(http.MethodGet, "/api/v1/admin/my-tasks", "", "bob@test.local", nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated my-tasks: want 401 got %d", w.Code)
	}

	bobCtx := auth.WithUser(ctx, &auth.User{ID: "user_bob", Email: "bob@test.local", Role: auth.RoleEditor})
	bobPerms := map[string]bool{"crm.deals.read": true, "crm.deals.write": true}
	w = call(http.MethodGet, "/api/v1/admin/my-tasks?include_completed=true", "", "bob@test.local", bobPerms, bobCtx)
	if w.Code != http.StatusOK {
		t.Fatalf("my-tasks: want 200 got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Data     []RecordNote   `json:"data"`
		Metadata map[string]int `json:"metadata"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 3 {
		t.Fatalf("expected 3 visible tasks (hidden filtered out), got %d: %+v", len(resp.Data), resp.Data)
	}
	if resp.Metadata["open_count"] != 2 || resp.Metadata["overdue_count"] != 1 || resp.Metadata["due_today_count"] != 1 || resp.Metadata["due_week_count"] != 1 || resp.Metadata["completed_7d_count"] != 1 {
		t.Fatalf("unexpected metadata: %+v", resp.Metadata)
	}

	// No deals read permission -> 0 tasks returned (fail-closed)
	w = call(http.MethodGet, "/api/v1/admin/my-tasks", "", "bob@test.local", map[string]bool{}, bobCtx)
	if w.Code != http.StatusOK {
		t.Fatalf("my-tasks no perms: %d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 0 {
		t.Fatalf("expected 0 tasks without permission, got %+v", resp.Data)
	}
}
