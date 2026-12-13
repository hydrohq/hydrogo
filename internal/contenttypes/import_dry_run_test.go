package contenttypes

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/xlsx"
)

const importSchemaYAML = `id: orders
label: Orders
fields:
  - {id: code, label: Code, kind: text, required: true, unique: true}
  - {id: seq_no, label: Sequence, kind: text, sequence: {prefix: "ORD-", pad: 4}}
  - {id: qty, label: Quantity, kind: number, required: true, min: 1, max: 100}
  - {id: unit_price, label: Unit Price, kind: number, decimals: 2}
  - {id: total, label: Total, kind: number, decimals: 2, computed: "qty * unit_price"}
  - {id: priority, label: Priority, kind: select, options: [low, normal, high]}
  - {id: due_date, label: Due Date, kind: date}
  - {id: active, label: Active, kind: boolean}
  - {id: notes, label: Notes, kind: richtext}
  - {id: status, label: Status, kind: select, options: [draft, approved]}
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: approved}
rules:
  - assert: "qty > 0"
    message: "Quantity must be positive"
`

func TestImportTemplateCSVAndXLSX(t *testing.T) {
	service, types := newServiceFor(t, importSchemaYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/orders"

	// Empty CSV template excludes computed, sequence, and state fields.
	rec := rawCall(t, admin, http.MethodGet, base+"/_template", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty csv template: %d %s", rec.Code, rec.Body)
	}
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(rows) != 1 {
		t.Fatalf("empty csv template rows=%v err=%v", rows, err)
	}
	headerLine := strings.Join(rows[0], ",")
	if headerLine != "code,qty,unit_price,priority,due_date,active,notes" {
		t.Fatalf("unexpected template header: %q", headerLine)
	}

	// Example-populated CSV template.
	rec = rawCall(t, admin, http.MethodGet, base+"/_template?format=csv&examples=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("example csv template: %d %s", rec.Code, rec.Body)
	}
	rows, err = csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("example csv template rows=%d err=%v", len(rows), err)
	}

	// Example-populated XLSX template.
	rec = rawCall(t, admin, http.MethodGet, base+"/_template?format=xlsx&examples=true", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "spreadsheetml.sheet") {
		t.Fatalf("xlsx template: %d ct=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	xRows, err := xlsx.Read(bytes.NewReader(rec.Body.Bytes()), 1<<20, 100)
	if err != nil || len(xRows) != 3 || strings.Join(xRows[0], ",") != headerLine {
		t.Fatalf("xlsx template parsed=%v err=%v", xRows, err)
	}

	// Bad query parameters return 400.
	if bad := rawCall(t, admin, http.MethodGet, base+"/_template?format=pdf", ""); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad format: %d", bad.Code)
	}
	if bad := rawCall(t, admin, http.MethodGet, base+"/_template?examples=maybe", ""); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad examples: %d", bad.Code)
	}
}

func TestDryRunReportsRowAndFieldErrorsAndWarningsWithoutWriting(t *testing.T) {
	service, types := newServiceFor(t, importSchemaYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/orders"

	// Seed one existing record to test unique "taken" detection.
	if _, err := service.CreateRecord(context.Background(), "orders", map[string]any{
		"code": "EXISTING-1",
		"qty":  float64(5),
	}); err != nil {
		t.Fatalf("seed record: %v", err)
	}

	// Row 1: valid with warnings (whitespace trimmed, richtext script sanitized, formula prefix).
	// Row 2: missing required code, qty out of range (0 < min 1), invalid boolean, invalid date, invalid select.
	// Row 3: duplicate code in file ("A-1") and taken code ("EXISTING-1" in row 4).
	csvBody := strings.Join([]string{
		"code,qty,unit_price,priority,due_date,active,notes",
		" A-1 ,2,10.50,high,2026-03-01,true,<p>ok</p><script>alert(1)</script>",
		",0,10.50,urgent,not-a-date,maybe,",
		"A-1,3,1.00,low,2026-03-02,false,=SUM(A1)",
		"EXISTING-1,4,2.00,normal,2026-03-03,true,plain",
	}, "\n")

	rec := rawCall(t, admin, http.MethodPost, base+"/_import?dry_run=1", csvBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("dry_run status=%d body=%s", rec.Code, rec.Body)
	}
	var decoded struct {
		Data ImportDryRunReport `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal dry_run: %v", err)
	}
	report := decoded.Data
	if report.Valid || report.DryRun != true || report.Rows != 4 || report.Created != 0 {
		t.Fatalf("unexpected dry_run summary: %+v", report)
	}
	if report.ValidRows != 1 || report.InvalidRows != 3 {
		t.Fatalf("valid_rows=%d invalid_rows=%d, want 1/3", report.ValidRows, report.InvalidRows)
	}
	if report.DryRunToken != "" {
		t.Fatalf("invalid dry_run must not issue a token: %q", report.DryRunToken)
	}

	assertHasIssue := func(issues []ImportIssue, row int, field, code string) {
		t.Helper()
		for _, issue := range issues {
			if issue.Row == row && issue.Field == field && issue.Code == code {
				return
			}
		}
		t.Fatalf("missing issue row=%d field=%q code=%q in %+v", row, field, code, issues)
	}

	assertHasIssue(report.Errors, 2, "code", "required")
	assertHasIssue(report.Errors, 2, "qty", "invalid")
	assertHasIssue(report.Errors, 2, "priority", "invalid")
	assertHasIssue(report.Errors, 2, "due_date", "invalid")
	assertHasIssue(report.Errors, 2, "active", "invalid")
	assertHasIssue(report.Errors, 3, "code", "duplicate_in_file")
	assertHasIssue(report.Errors, 4, "code", "taken")

	assertHasIssue(report.Warnings, 1, "code", "whitespace_trimmed")
	assertHasIssue(report.Warnings, 1, "notes", "sanitized")
	assertHasIssue(report.Warnings, 3, "notes", "formula_prefix")

	// Verify DB still has only the 1 seeded record (no writes, no sequence advance).
	listed, err := service.QueryRecords(context.Background(), "orders", collections.Query{Limit: 20})
	if err != nil || len(listed) != 1 {
		t.Fatalf("dry_run mutated DB: count=%d err=%v", len(listed), err)
	}
}

func TestDryRunAndCommitSupportXLSXAndIdempotencyConcurrently(t *testing.T) {
	service, types := newServiceFor(t, importSchemaYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/orders"

	var xlsxBuf bytes.Buffer
	if err := xlsx.Write(&xlsxBuf, [][]string{
		{"code", "qty", "unit_price", "priority", "active"},
		{"XLS-1", "2", "15.00", "normal", "true"},
		{"XLS-2", "3", "20.00", "high", "false"},
	}); err != nil {
		t.Fatalf("xlsx.Write: %v", err)
	}

	// Multipart XLSX dry-run.
	var mpBody bytes.Buffer
	mw := multipart.NewWriter(&mpBody)
	fw, err := mw.CreateFormFile("file", "orders.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(xlsxBuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, base+"/_import?dry_run=1", &mpBody)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("xlsx dry_run: %d %s", rec.Code, rec.Body)
	}
	var dryResp struct {
		Data ImportDryRunReport `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dryResp); err != nil {
		t.Fatalf("unmarshal dry_run: %v", err)
	}
	if !dryResp.Data.Valid || dryResp.Data.DryRunToken == "" {
		t.Fatalf("expected valid dry_run with token, got %+v", dryResp.Data)
	}
	token := dryResp.Data.DryRunToken

	// Concurrent commits with the same dry_run_token must create records exactly once.
	const workers = 12
	var wg sync.WaitGroup
	wg.Add(workers)
	statuses := make([]int, workers)
	replays := make([]bool, workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			payload := fmt.Sprintf(`{"dry_run_token":%q}`, token)
			r := httptest.NewRequest(http.MethodPost, base+"/_import/commit", strings.NewReader(payload))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			admin.ServeHTTP(w, r)
			statuses[idx] = w.Code
			var out struct {
				Data map[string]any `json:"data"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &out)
			if v, ok := out.Data["idempotent_replay"].(bool); ok {
				replays[idx] = v
			}
		}(i)
	}
	wg.Wait()

	replayCount := 0
	for i, st := range statuses {
		if st != http.StatusOK {
			t.Fatalf("worker %d status=%d, want 200", i, st)
		}
		if replays[i] {
			replayCount++
		}
	}
	if replayCount != workers-1 {
		t.Fatalf("replayCount=%d, want %d", replayCount, workers-1)
	}

	listed, err := service.QueryRecords(context.Background(), "orders", collections.Query{Limit: 20})
	if err != nil || len(listed) != 2 {
		t.Fatalf("after concurrent commit count=%d err=%v", len(listed), err)
	}

	// Idempotency-Key header concurrency & conflict test.
	csvPayload := "code,qty\nIDEM-1,1\nIDEM-2,2\n"
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPost, base+"/_import", strings.NewReader(csvPayload))
			r.Header.Set("Content-Type", "text/csv")
			r.Header.Set("Idempotency-Key", "batch-key-1")
			w := httptest.NewRecorder()
			admin.ServeHTTP(w, r)
			statuses[idx] = w.Code
		}(i)
	}
	wg.Wait()
	for i, st := range statuses {
		if st != http.StatusOK {
			t.Fatalf("idem worker %d status=%d, want 200", i, st)
		}
	}
	listed, err = service.QueryRecords(context.Background(), "orders", collections.Query{Limit: 20})
	if err != nil || len(listed) != 4 {
		t.Fatalf("after idem commit count=%d err=%v", len(listed), err)
	}

	// Reusing Idempotency-Key with a different payload must return 409 Conflict.
	conflictReq := httptest.NewRequest(http.MethodPost, base+"/_import", strings.NewReader("code,qty\nDIFF-1,9\n"))
	conflictReq.Header.Set("Content-Type", "text/csv")
	conflictReq.Header.Set("Idempotency-Key", "batch-key-1")
	conflictRec := httptest.NewRecorder()
	admin.ServeHTTP(conflictRec, conflictReq)
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %d %s", conflictRec.Code, conflictRec.Body)
	}
}

func TestDryRunTokenAndIdempotencyAreTenantIsolated(t *testing.T) {
	service, types := newServiceFor(t, importSchemaYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/orders"

	scopeA, err := tenant.NewScope("tenant-a", "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	scopeB, err := tenant.NewScope("tenant-b", "tenant-b")
	if err != nil {
		t.Fatal(err)
	}

	// Dry-run in tenant A.
	reqA := httptest.NewRequest(http.MethodPost, base+"/_import?dry_run=1", strings.NewReader("code,qty\nTA-1,1\n"))
	reqA = reqA.WithContext(tenant.WithScope(reqA.Context(), scopeA))
	reqA.Header.Set("Content-Type", "text/csv")
	recA := httptest.NewRecorder()
	admin.ServeHTTP(recA, reqA)
	if recA.Code != http.StatusOK {
		t.Fatalf("tenant A dry_run: %d %s", recA.Code, recA.Body)
	}
	var dryA struct {
		Data ImportDryRunReport `json:"data"`
	}
	if err := json.Unmarshal(recA.Body.Bytes(), &dryA); err != nil {
		t.Fatal(err)
	}

	// Using tenant A's dry_run_token in tenant B must be rejected (404).
	reqB := httptest.NewRequest(http.MethodPost, base+"/_import/commit", strings.NewReader(fmt.Sprintf(`{"dry_run_token":%q}`, dryA.Data.DryRunToken)))
	reqB = reqB.WithContext(tenant.WithScope(reqB.Context(), scopeB))
	reqB.Header.Set("Content-Type", "application/json")
	recB := httptest.NewRecorder()
	admin.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant token commit: got %d, want 404 (%s)", recB.Code, recB.Body)
	}

	// Same Idempotency-Key in tenant A vs tenant B must be isolated.
	idemA := httptest.NewRequest(http.MethodPost, base+"/_import", strings.NewReader("code,qty\nISO-A,1\n"))
	idemA = idemA.WithContext(tenant.WithScope(idemA.Context(), scopeA))
	idemA.Header.Set("Content-Type", "text/csv")
	idemA.Header.Set("Idempotency-Key", "shared-client-key")
	recIdemA := httptest.NewRecorder()
	admin.ServeHTTP(recIdemA, idemA)
	if recIdemA.Code != http.StatusOK {
		t.Fatalf("tenant A idem: %d %s", recIdemA.Code, recIdemA.Body)
	}

	idemB := httptest.NewRequest(http.MethodPost, base+"/_import", strings.NewReader("code,qty\nISO-B,2\n"))
	idemB = idemB.WithContext(tenant.WithScope(idemB.Context(), scopeB))
	idemB.Header.Set("Content-Type", "text/csv")
	idemB.Header.Set("Idempotency-Key", "shared-client-key")
	recIdemB := httptest.NewRecorder()
	admin.ServeHTTP(recIdemB, idemB)
	if recIdemB.Code != http.StatusOK {
		t.Fatalf("tenant B idem: %d %s", recIdemB.Code, recIdemB.Body)
	}
	var bodyB struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(recIdemB.Body.Bytes(), &bodyB)
	if bodyB.Data["idempotent_replay"] == true {
		t.Fatalf("tenant B unexpectedly replayed tenant A's idempotency key: %+v", bodyB.Data)
	}
}

const importHookSchemaYAML = `id: orders
label: Orders
fields:
  - {id: code, label: Code, kind: text, required: true, unique: true}
  - {id: qty, label: Quantity, kind: number, required: true, min: 1}
hooks:
  - {on: create, service: guard}
`

// A dry run must not call create hooks: the commit calls them again, so the
// guard service would see every row twice.
func TestImportDryRunDoesNotCallCreateHooks(t *testing.T) {
	service, types := newServiceFor(t, importHookSchemaYAML)
	var calls int
	var guard sync.Mutex
	admin := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Hook: func(ctx context.Context, serviceName string, event HookEvent) (int, string, error) {
			guard.Lock()
			calls++
			guard.Unlock()
			return http.StatusOK, "", nil
		},
	})
	base := AdminAPIPath + "/orders"

	rec := rawCall(t, admin, http.MethodPost, base+"/_import?dry_run=1", "code,qty\nHOOK-1,1\n")
	if rec.Code != http.StatusOK {
		t.Fatalf("dry_run status=%d body=%s", rec.Code, rec.Body)
	}
	if calls != 0 {
		t.Fatalf("dry run called the create hook %d times, want 0", calls)
	}
	var dry struct {
		Data ImportDryRunReport `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || dry.Data.DryRunToken == "" {
		t.Fatalf("dry_run token missing: err=%v body=%s", err, rec.Body)
	}

	commit := rawCall(t, admin, http.MethodPost, base+"/_import/commit",
		fmt.Sprintf(`{"dry_run_token":%q}`, dry.Data.DryRunToken))
	if commit.Code != http.StatusOK {
		t.Fatalf("commit status=%d body=%s", commit.Code, commit.Body)
	}
	if calls != 1 {
		t.Fatalf("commit called the create hook %d times, want exactly 1", calls)
	}

	direct := rawCall(t, admin, http.MethodPost, base+"/_import", "code,qty\nHOOK-2,2\n")
	if direct.Code != http.StatusOK {
		t.Fatalf("import status=%d body=%s", direct.Code, direct.Body)
	}
	if calls != 2 {
		t.Fatalf("second import called the create hook %d times in total, want 2 (one per commit)", calls)
	}
}
