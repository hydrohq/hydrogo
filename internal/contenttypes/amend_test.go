package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const amendInvoiceYAML = `id: amend_invoices
label: Invoices
revisions: true
rules:
  - when: "status == 'posted' || status == 'cancelled'"
    immutable: true
    message: "Posted or cancelled invoices are immutable"
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: posted}
    - {from: posted, to: cancelled}
  amend:
    cancel_state: cancelled
    amended_from_field: amended_from
    number_field: number
    permission: invoice.amend
fields:
  - {id: number, label: Number, kind: text, sequence: {prefix: "INV-{yyyy}-", pad: 5}}
  - {id: status, label: Status, kind: select, options: [draft, posted, cancelled]}
  - {id: total, label: Total, kind: number, decimals: 2}
  - {id: amended_from, label: Amended From, kind: relation, to: amend_invoices}
`

type recordedAudit struct {
	action   string
	targetID string
	before   map[string]any
	after    map[string]any
}

type spyAuditRecorder struct {
	mu      sync.Mutex
	entries []recordedAudit
}

func (s *spyAuditRecorder) RecordDetails(_ context.Context, action, targetID string, before, after []byte) error {
	var b, a map[string]any
	if len(before) > 0 {
		_ = json.Unmarshal(before, &b)
	}
	if len(after) > 0 {
		_ = json.Unmarshal(after, &a)
	}
	s.mu.Lock()
	s.entries = append(s.entries, recordedAudit{action: action, targetID: targetID, before: b, after: a})
	s.mu.Unlock()
	return nil
}

func TestAmendHTTPFlowAndAuditChain(t *testing.T) {
	service, types := newServiceFor(t, amendInvoiceYAML)
	auditSpy := &spyAuditRecorder{}
	base := AdminAPIPath + "/amend_invoices"

	admin := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Actor:     func(*http.Request) string { return "alice@example.test" },
		Can:       func(_ *http.Request, p string) bool { return p == "invoice.amend" },
		Audit:     auditSpy,
	})

	// Create draft -> sequence assigns -00001.
	created, body := call(t, admin, http.MethodPost, base, `{"total":120.50}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	v1 := data(t, body)
	v1ID := v1["id"].(string)
	v1Num := v1["number"].(string)
	if !strings.HasSuffix(v1Num, "-00001") {
		t.Fatalf("unexpected sequence number: %q", v1Num)
	}

	// Post -> immutable: PUT and DELETE must fail with 422.
	if resp, _ := call(t, admin, http.MethodPost, base+"/"+v1ID+"/state", `{"to":"posted","version":1}`); resp.Code != http.StatusOK {
		t.Fatalf("post: %d %s", resp.Code, resp.Body)
	}
	if resp, _ := call(t, admin, http.MethodPut, base+"/"+v1ID, `{"total":999}`); resp.Code != http.StatusUnprocessableEntity {
		t.Fatalf("edit immutable: %d %s", resp.Code, resp.Body)
	}
	if resp, _ := call(t, admin, http.MethodDelete, base+"/"+v1ID, ""); resp.Code != http.StatusUnprocessableEntity {
		t.Fatalf("delete immutable: %d %s", resp.Code, resp.Body)
	}

	// Without permission -> 403.
	denied := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return false }})
	if resp, _ := call(t, denied, http.MethodPost, base+"/"+v1ID+"/amend", `{}`); resp.Code != http.StatusForbidden {
		t.Fatalf("amend without permission: %d %s", resp.Code, resp.Body)
	}

	// Stale version -> 409.
	if resp, _ := call(t, admin, http.MethodPost, base+"/"+v1ID+"/amend", `{"version":1}`); resp.Code != http.StatusConflict {
		t.Fatalf("amend stale version: %d %s", resp.Code, resp.Body)
	}

	// Valid amend -> 201 Created, source cancelled, v2 draft created with amended_from.
	amendResp, amendBody := call(t, admin, http.MethodPost, base+"/"+v1ID+"/amend", `{"version":2}`)
	if amendResp.Code != http.StatusCreated {
		t.Fatalf("amend: %d %s", amendResp.Code, amendResp.Body)
	}
	v2 := data(t, amendBody)
	v2ID := v2["id"].(string)
	if v2["status"] != "draft" || v2["number"] != v1Num+"-v2" || v2["amended_from"] != v1ID {
		t.Fatalf("unexpected v2 draft: %v", v2)
	}
	meta, _ := amendBody["metadata"].(map[string]any)
	cancelled, _ := meta["cancelled"].(map[string]any)
	if cancelled["status"] != "cancelled" || int(cancelled["version"].(float64)) != 3 {
		t.Fatalf("unexpected cancelled meta: %v", meta)
	}

	// Audit trail check (record CRUD/state events may also be present).
	var amendEntries []recordedAudit
	for _, recorded := range auditSpy.entries {
		if recorded.action == "content.amend" {
			amendEntries = append(amendEntries, recorded)
		}
	}
	if len(amendEntries) != 1 {
		t.Fatalf("expected 1 amend audit entry, got %d (all: %+v)", len(amendEntries), auditSpy.entries)
	}
	entry := amendEntries[0]
	if entry.action != "content.amend" || entry.targetID != "amend_invoices/"+v2ID {
		t.Fatalf("unexpected audit entry: %+v", entry)
	}
	if entry.before["source_id"] != v1ID || entry.after["amended_from"] != v1ID || entry.after["actor"] != "alice@example.test" || entry.after["amended_number"] != v1Num+"-v2" {
		t.Fatalf("incomplete audit payload: before=%v after=%v", entry.before, entry.after)
	}

	// Double amend -> 409 Conflict.
	if resp, _ := call(t, admin, http.MethodPost, base+"/"+v1ID+"/amend", `{}`); resp.Code != http.StatusConflict {
		t.Fatalf("double amend: %d %s", resp.Code, resp.Body)
	}

	// Post v2 and amend to v3 -> chain preserved.
	if resp, _ := call(t, admin, http.MethodPost, base+"/"+v2ID+"/state", `{"to":"posted","version":1}`); resp.Code != http.StatusOK {
		t.Fatalf("post v2: %d %s", resp.Code, resp.Body)
	}
	amendV3, bodyV3 := call(t, admin, http.MethodPost, base+"/"+v2ID+"/amend", `{}`)
	if amendV3.Code != http.StatusCreated {
		t.Fatalf("amend v2: %d %s", amendV3.Code, amendV3.Body)
	}
	v3 := data(t, bodyV3)
	if v3["number"] != v1Num+"-v3" || v3["amended_from"] != v2ID {
		t.Fatalf("unexpected v3 draft: %v", v3)
	}

	// Next new invoice still gets -00002 (no sequence gap).
	nextInv, nextBody := call(t, admin, http.MethodPost, base, `{"total":10}`)
	if nextInv.Code != http.StatusCreated || !strings.HasSuffix(data(t, nextBody)["number"].(string), "-00002") {
		t.Fatalf("next invoice sequence broken: %d %v", nextInv.Code, nextBody)
	}
}

func TestAmendHTTPConcurrentDoubleAmend(t *testing.T) {
	service, types := newServiceFor(t, amendInvoiceYAML)
	auditSpy := &spyAuditRecorder{}
	base := AdminAPIPath + "/amend_invoices"

	admin := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Actor:     func(*http.Request) string { return "bob@example.test" },
		Can:       func(*http.Request, string) bool { return true },
		Audit:     auditSpy,
	})

	_, body := call(t, admin, http.MethodPost, base, `{"total":50}`)
	id := data(t, body)["id"].(string)
	if resp, _ := call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"posted","version":1}`); resp.Code != http.StatusOK {
		t.Fatalf("post: %d %s", resp.Code, resp.Body)
	}

	const workers = 8
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		created   int
		conflicts int
		other     []int
	)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodPost, base+"/"+id+"/amend", strings.NewReader(`{"version":2}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			admin.ServeHTTP(rec, req)
			mu.Lock()
			defer mu.Unlock()
			switch rec.Code {
			case http.StatusCreated:
				created++
			case http.StatusConflict:
				conflicts++
			default:
				other = append(other, rec.Code)
			}
		}()
	}
	close(start)
	wg.Wait()

	if created != 1 || conflicts != workers-1 || len(other) != 0 {
		t.Fatalf("concurrent HTTP amend: created=%d conflicts=%d other=%v", created, conflicts, other)
	}
	amendCount := 0
	for _, recorded := range auditSpy.entries {
		if recorded.action == "content.amend" {
			amendCount++
		}
	}
	if amendCount != 1 {
		t.Fatalf("expected 1 amend audit entry for winning amend, got %d (all: %+v)", amendCount, auditSpy.entries)
	}
}
