package contenttypes

import (
	"net/http"
	"testing"
)

func TestRecordMutationsEmitTargetedAuditEvents(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	auditSpy := &spyAuditRecorder{}
	runner := &recordingRunner{output: map[string]any{"ok": true}}
	admin := adminMux(AdminAPI{
		Service:      service,
		Types:        types,
		Authorize:    allowAll,
		Can:          func(*http.Request, string) bool { return true },
		Audit:        auditSpy,
		ActionRunner: runner,
		Idempotency:  NewMemoryIdempotency(),
	})
	base := AdminAPIPath + "/orders"

	res, body := call(t, admin, http.MethodPost, base, `{"status":"draft","quantity":2}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)
	target := "orders/" + id

	res, _ = call(t, admin, http.MethodPut, base+"/"+id, `{"status":"draft","quantity":5,"version":1}`)
	if res.Code != http.StatusOK {
		t.Fatalf("update: %d %s", res.Code, res.Body)
	}
	res, _ = call(t, admin, http.MethodPost, base+"/"+id+"/actions/notify", `{"version":2,"inputs":{"message":"hi"}}`)
	if res.Code != http.StatusOK {
		t.Fatalf("action: %d %s", res.Code, res.Body)
	}
	res, _ = call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"approved","version":2,"inputs":{"comment":"ok"}}`)
	if res.Code != http.StatusOK {
		t.Fatalf("state: %d %s", res.Code, res.Body)
	}
	res, _ = call(t, admin, http.MethodDelete, base+"/"+id, "")
	if res.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.Code, res.Body)
	}

	seen := map[string]int{}
	for _, entry := range auditSpy.entries {
		if entry.targetID != target {
			continue
		}
		seen[entry.action]++
		switch entry.action {
		case "content.create":
			if entry.after["quantity"] != float64(2) {
				t.Errorf("create audit after = %+v", entry.after)
			}
		case "content.update":
			if entry.before["quantity"] != float64(2) || entry.after["quantity"] != float64(5) {
				t.Errorf("update audit before=%+v after=%+v", entry.before, entry.after)
			}
		case "content.state":
			if entry.before["status"] != "draft" || entry.after["status"] != "approved" {
				t.Errorf("state audit before=%+v after=%+v", entry.before, entry.after)
			}
		case "content.action":
			if entry.before == nil || entry.after == nil {
				t.Errorf("action audit missing snapshots: %+v", entry)
			}
		case "content.delete":
			if entry.before["quantity"] != float64(5) {
				t.Errorf("delete audit before = %+v", entry.before)
			}
		}
	}
	for _, action := range []string{"content.create", "content.update", "content.state", "content.action", "content.delete"} {
		if seen[action] != 1 {
			t.Errorf("expected one %s audit event for %s, got %d (all: %+v)", action, target, seen[action], auditSpy.entries)
		}
	}
}

func TestRevisionedTypeDoesNotEmitDuplicateContentAuditEvents(t *testing.T) {
	service, types := newServiceFor(t, adminFAQ)
	auditSpy := &spyAuditRecorder{}
	admin := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Audit:     auditSpy,
	})
	base := AdminAPIPath + "/faq"

	res, body := call(t, admin, http.MethodPost, base, `{"question":"Why?","category":"general"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)
	res, _ = call(t, admin, http.MethodPut, base+"/"+id, `{"question":"Why not?","category":"general","version":1}`)
	if res.Code != http.StatusOK {
		t.Fatalf("update: %d %s", res.Code, res.Body)
	}
	for _, entry := range auditSpy.entries {
		if entry.targetID == "faq/"+id && (entry.action == "content.create" || entry.action == "content.update") {
			t.Fatalf("revisioned type should rely on revisions, got duplicate %s audit: %+v", entry.action, entry)
		}
	}
}
