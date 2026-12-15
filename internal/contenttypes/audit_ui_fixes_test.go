package contenttypes

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
)

const uiFixProjectYAML = `id: qa_projects
label: QA Projects
title_field: title
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: status, label: Status, kind: select, options: [planning, active, done], filterable: true}
  - {id: owner, label: Owner, kind: text, filterable: true}
  - {id: starts_at, label: Starts at, kind: datetime, required: true}
  - {id: ends_at, label: Ends at, kind: datetime, required: true}
  - id: lines
    label: Lines
    kind: lines
    required: true
    min_rows: 1
    total_field: line_total
    quantity_field: quantity
    unit_price_field: unit_price
    fields:
      - {id: description, label: Description, kind: text, required: true}
      - {id: quantity, label: Quantity, kind: number}
      - {id: unit_price, label: Unit price, kind: number, decimals: 2}
      - {id: line_total, label: Line total, kind: number, decimals: 2}
views:
  calendar: {id: schedule, label: Schedule, starts_at: starts_at, ends_at: ends_at}
`

const uiFixClientYAML = `id: companies
label: Companies
title_field: name
fields:
  - {id: name, label: Name, kind: text, required: true}
`

func TestStatusFieldFilterAndViewTabShorthand(t *testing.T) {
	service, types := newServiceFor(t, uiFixProjectYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/qa_projects"
	createWithDay := func(title, status, owner, day string) string {
		body, _ := json.Marshal(map[string]any{
			"title": title, "status": status, "owner": owner,
			"starts_at": "2026-12-" + day + "T09:00:00Z", "ends_at": "2026-12-" + day + "T10:00:00Z",
			"lines": []map[string]any{{"description": "Work", "quantity": 1, "unit_price": 10}},
		})
		res, decoded := callHeaders(t, admin, http.MethodPost, base, string(body), map[string]string{"Content-Type": "application/json", "Idempotency-Key": "create-" + title})
		if res.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", res.Code, res.Body)
		}
		return data(t, decoded)["id"].(string)
	}
	createWithDay("Active one", "active", "alice", "20")
	createWithDay("Planning one", "planning", "alice", "21")
	createWithDay("Active other", "active", "bob", "22")

	// ?status=active filters the user field instead of returning 400.
	res, body := call(t, admin, http.MethodGet, base+"?status=active", "")
	if res.Code != http.StatusOK {
		t.Fatalf("status field filter: %d %s", res.Code, res.Body)
	}
	if items := body["data"].([]any); len(items) != 2 {
		t.Fatalf("status=active returned %d records, want 2", len(items))
	}
	// The documented view-tab shorthand (owner=...&status=...) works too.
	res, body = call(t, admin, http.MethodGet, base+"?owner=alice&status=planning", "")
	if res.Code != http.StatusOK {
		t.Fatalf("view tab shorthand: %d %s", res.Code, res.Body)
	}
	if items := body["data"].([]any); len(items) != 1 || items[0].(map[string]any)["title"] != "Planning one" {
		t.Fatalf("shorthand result = %v", body["data"])
	}
	// Aggregate/export share the scoped query builder.
	if res, _ := call(t, admin, http.MethodGet, base+"/_export?status=active", ""); res.Code != http.StatusOK || strings.Count(strings.TrimSpace(res.Body.String()), "\n") < 2 {
		t.Fatalf("export with status field filter: %d %s", res.Code, res.Body.String())
	}
	// A drafts type keeps publication meaning for ?status=.
	service2, types2 := newServiceFor(t, adminFAQ)
	admin2 := adminMux(AdminAPI{Service: service2, Types: types2, Authorize: allowAll})
	if res, _ := call(t, admin2, http.MethodGet, AdminAPIPath+"/faq?status=published", ""); res.Code != http.StatusOK {
		t.Fatalf("drafts status=published: %d %s", res.Code, res.Body)
	}
	if res, _ := call(t, admin2, http.MethodGet, AdminAPIPath+"/faq?status=open", ""); res.Code != http.StatusBadRequest {
		t.Fatalf("drafts status=open must stay 400, got %d", res.Code)
	}
}

func TestPartialPutKeepsCalendarAndLinesFields(t *testing.T) {
	service, types := newServiceFor(t, uiFixProjectYAML, uiFixClientYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, WriteIdempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex()})
	base := AdminAPIPath + "/qa_projects"
	created, body := callHeaders(t, admin, http.MethodPost, base, `{"title":"Brand refresh","status":"planning","starts_at":"2026-12-20T09:00","ends_at":"2026-12-20T10:00","lines":[{"description":"Discovery","quantity":2,"unit_price":25}]}`, map[string]string{"Idempotency-Key": "create-partial"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, body)["id"].(string)
	// A partial PUT changing only title succeeds, keeps the slot and lines, and
	// does not fail with "starts_at required" or "lines required".
	updated, body := callHeaders(t, admin, http.MethodPut, base+"/"+id, `{"version":1,"title":"Brand refresh v2"}`, map[string]string{"Idempotency-Key": "update-partial"})
	if updated.Code != http.StatusOK {
		t.Fatalf("partial update: %d %s", updated.Code, updated.Body)
	}
	rec := data(t, body)
	if rec["title"] != "Brand refresh v2" || rec["status"] != "planning" || rec["starts_at"] != "2026-12-20T09:00" {
		t.Fatalf("partial update lost fields: %v", rec)
	}
	if lines, ok := rec["lines"].([]any); !ok || len(lines) != 1 {
		t.Fatalf("partial update lost lines: %v", rec["lines"])
	}
	// Moving the card through the Kanban payload (only status + version) works.
	moved, _ := callHeaders(t, admin, http.MethodPut, base+"/"+id, `{"version":2,"status":"active"}`, map[string]string{"Idempotency-Key": "move-partial"})
	if moved.Code != http.StatusOK {
		t.Fatalf("kanban move: %d %s", moved.Code, moved.Body)
	}
}

func TestLinesImportTemplateDryRunAndCommit(t *testing.T) {
	service, types := newServiceFor(t, uiFixProjectYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, ImportStore: NewImportStore()})
	base := AdminAPIPath + "/qa_projects"

	template := rawCall(t, admin, http.MethodGet, base+"/_template?format=csv&examples=1", "")
	if template.Code != http.StatusOK {
		t.Fatalf("template: %d %s", template.Code, template.Body)
	}
	templateBody := template.Body.String()
	rows, err := csv.NewReader(strings.NewReader(templateBody)).ReadAll()
	if err != nil || len(rows) != 3 || !strings.Contains(strings.Join(rows[0], ","), "lines") {
		t.Fatalf("template rows=%v err=%v", rows, err)
	}
	// The product's own example template must pass its own dry-run.
	dry := rawCall(t, admin, http.MethodPost, base+"/_import?dry_run=1", templateBody)
	if dry.Code != http.StatusOK {
		t.Fatalf("dry run: %d %s", dry.Code, dry.Body)
	}
	var envelope struct {
		Data ImportDryRunReport `json:"data"`
	}
	if err := json.Unmarshal(dry.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode report: %v (%s)", err, dry.Body)
	}
	report := envelope.Data
	if !report.Valid || report.ValidRows != 2 || report.DryRunToken == "" {
		t.Fatalf("example template dry run failed: %+v", report)
	}
	commit := callHeadersNoBody(t, admin, http.MethodPost, base+"/_import/commit", `{"dry_run_token":"`+report.DryRunToken+`"}`)
	if commit.Code != http.StatusOK {
		t.Fatalf("commit: %d %s", commit.Code, commit.Body)
	}
	_, listed := call(t, admin, http.MethodGet, base, "")
	items := listed["data"].([]any)
	if len(items) != 2 {
		t.Fatalf("committed records = %d", len(items))
	}
	if lines, ok := items[0].(map[string]any)["lines"].([]any); !ok || len(lines) != 1 {
		t.Fatalf("imported record has no lines: %v", items[0])
	}
	// A non-JSON lines cell gives a clear error naming the field.
	bad := "title,status,starts_at,ends_at,lines\nBad,active,2026-12-20T09:00,2026-12-20T10:00,not-json\n"
	badRes := rawCall(t, admin, http.MethodPost, base+"/_import?dry_run=1", bad)
	if badRes.Code != http.StatusOK || !strings.Contains(badRes.Body.String(), "JSON array of row objects") {
		t.Fatalf("invalid lines message: %d %s", badRes.Code, badRes.Body)
	}
}

func callHeadersNoBody(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPrintResolvesRelationLinesDatesAndFavicon(t *testing.T) {
	service, types := newServiceFor(t, uiFixProjectYAML, uiFixClientYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, WriteIdempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex()})
	companyRes, companyBody := callHeaders(t, admin, http.MethodPost, AdminAPIPath+"/companies", `{"name":"Acme Corp"}`, nil)
	if companyRes.Code != http.StatusCreated {
		t.Fatalf("company: %d %s", companyRes.Code, companyRes.Body)
	}
	companyID := data(t, companyBody)["id"].(string)
	// Add a relation field through a second type sharing the print path.
	_ = companyID
	res, body := callHeaders(t, admin, http.MethodPost, AdminAPIPath+"/qa_projects", `{"title":"Brand refresh","starts_at":"2026-12-20T09:00","ends_at":"2026-12-20T10:00","lines":[{"description":"Discovery workshop","quantity":2,"unit_price":25}]}`, map[string]string{"Idempotency-Key": "print-1"})
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)
	printRes := rawCall(t, admin, http.MethodGet, AdminAPIPath+"/qa_projects/"+id+"/print/document", "")
	if printRes.Code != http.StatusOK {
		t.Fatalf("print: %d %s", printRes.Code, printRes.Body)
	}
	html := printRes.Body.String()
	for _, want := range []string{"Brand refresh", "Discovery workshop", "2026-12-20 09:00 UTC", `<link rel="icon" href="data:,">`, `<table class="items">`} {
		if !strings.Contains(html, want) {
			t.Fatalf("print output missing %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "description: Discovery workshop") {
		t.Fatalf("lines still rendered as flat text:\n%s", html)
	}
}

const uiFixCompanyProjectYAML = `id: company_projects
label: Company Projects
title_field: title
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: client, label: Client, kind: relation, to: companies}
  - {id: starts_at, label: Starts at, kind: datetime}
  - {id: ends_at, label: Ends at, kind: datetime}
  - id: lines
    label: Lines
    kind: lines
    fields:
      - {id: description, label: Description, kind: text}
      - {id: quantity, label: Quantity, kind: number}
      - {id: unit_price, label: Unit price, kind: number, decimals: 2}
`

func TestPrintRelationShowsTitleNotRawID(t *testing.T) {
	service, types := newServiceFor(t, uiFixCompanyProjectYAML, uiFixClientYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	_, companyBody := callHeaders(t, admin, http.MethodPost, AdminAPIPath+"/companies", `{"name":"Acme Corp"}`, nil)
	companyID := data(t, companyBody)["id"].(string)
	_, body := callHeaders(t, admin, http.MethodPost, AdminAPIPath+"/company_projects", `{"title":"Website","client":"`+companyID+`","starts_at":"2026-12-20T09:00","ends_at":"2026-12-20T10:00","lines":[{"description":"Design","quantity":1,"unit_price":100}]}`, nil)
	id := data(t, body)["id"].(string)
	res := rawCall(t, admin, http.MethodGet, AdminAPIPath+"/company_projects/"+id+"/print/document", "")
	if res.Code != http.StatusOK {
		t.Fatalf("print: %d %s", res.Code, res.Body)
	}
	html := res.Body.String()
	if !strings.Contains(html, "Acme Corp") {
		t.Fatalf("relation label missing:\n%s", html)
	}
	if strings.Contains(html, "<td>"+companyID+"</td>") {
		t.Fatalf("raw relation id printed:\n%s", html)
	}
}

type partialPutBarrierRepo struct {
	collections.Repository
	mu       sync.Mutex
	blocking bool
	entered  int
	arrived  chan struct{}
	release  chan struct{}
}

func (r *partialPutBarrierRepo) InTransaction(ctx context.Context, fn func(collections.Repository) error) error {
	tr, ok := r.Repository.(collections.Transactional)
	if !ok {
		return collections.ErrNoTransactions
	}
	return tr.InTransaction(ctx, fn)
}

func (r *partialPutBarrierRepo) GetRecord(ctx context.Context, collectionID, id string) (collections.Record, error) {
	rec, err := r.Repository.GetRecord(ctx, collectionID, id)
	if err != nil {
		return rec, err
	}
	r.mu.Lock()
	wait := r.blocking && r.entered < 2
	if wait {
		r.entered++
	}
	r.mu.Unlock()
	if wait {
		r.arrived <- struct{}{}
		<-r.release
	}
	return rec, nil
}

const uiFixPartialItemsYAML = `id: partial_items
label: Partial Items
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: status, label: Status, kind: select, options: [planning, active, done]}
  - {id: notes, label: Notes, kind: text}
`

func TestConcurrentPartialPutRejectsLostUpdate(t *testing.T) {
	service, types := newServiceFor(t, uiFixPartialItemsYAML)
	createdRecord, err := service.CreateRecord(context.Background(), "partial_items", map[string]any{
		"title": "Original", "status": "planning", "notes": "keep me",
	})
	if err != nil {
		t.Fatalf("seed record: %v", err)
	}
	id := createdRecord.ID
	barrier := &partialPutBarrierRepo{Repository: service.Repository, arrived: make(chan struct{}, 2), release: make(chan struct{})}
	service.Repository = barrier
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, WriteIdempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex()})
	base := AdminAPIPath + "/partial_items"
	barrier.mu.Lock()
	barrier.blocking = true
	barrier.mu.Unlock()

	responses := make(chan int, 2)
	var wg sync.WaitGroup
	put := func(key, payload string) {
		defer wg.Done()
		rec, _ := callHeaders(t, admin, http.MethodPut, base+"/"+id, payload, map[string]string{"Idempotency-Key": key})
		responses <- rec.Code
	}
	wg.Add(2)
	go put("put-title", `{"title":"Changed title"}`)
	go put("put-status", `{"status":"active"}`)
	<-barrier.arrived
	<-barrier.arrived
	close(barrier.release)
	wg.Wait()
	close(responses)
	var codes []int
	for code := range responses {
		codes = append(codes, code)
	}
	ok, conflict := 0, 0
	for _, code := range codes {
		switch code {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
			conflict++
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("concurrent partial PUT statuses = %v, want one 200 and one 409", codes)
	}
	got, err := service.GetRecord(context.Background(), "partial_items", id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 2 {
		t.Fatalf("stored version = %d, want 2 (no lost update)", got.Version)
	}
}

const uiFixLinesMinRowsYAML = `id: multi_lines
label: Multi Lines
fields:
  - {id: title, label: Title, kind: text, required: true}
  - id: lines
    label: Lines
    kind: lines
    required: true
    min_rows: 2
    fields:
      - {id: description, label: Description, kind: text, required: true}
      - {id: quantity, label: Quantity, kind: number, required: true}
`

func TestLinesTemplateHonorsMinRowsAndPassesDryRun(t *testing.T) {
	service, types := newServiceFor(t, uiFixLinesMinRowsYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, ImportStore: NewImportStore()})
	base := AdminAPIPath + "/multi_lines"
	template := rawCall(t, admin, http.MethodGet, base+"/_template?format=csv&examples=1", "")
	if template.Code != http.StatusOK {
		t.Fatalf("template: %d %s", template.Code, template.Body)
	}
	rows, err := csv.NewReader(strings.NewReader(template.Body.String())).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("template rows=%d err=%v, want header + 2 example rows", len(rows), err)
	}
	dry := rawCall(t, admin, http.MethodPost, base+"/_import?dry_run=1", template.Body.String())
	if dry.Code != http.StatusOK {
		t.Fatalf("dry run: %d %s", dry.Code, dry.Body)
	}
	var envelope struct {
		Data ImportDryRunReport `json:"data"`
	}
	if err := json.Unmarshal(dry.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Data.Valid {
		t.Fatalf("own min_rows=2 template failed dry-run: %+v", envelope.Data)
	}
}
