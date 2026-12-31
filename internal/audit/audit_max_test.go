package audit

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

type hijackRecorder struct {
	*httptest.ResponseRecorder
	flushed  bool
	hijacked bool
	err      error
}

func (h *hijackRecorder) Flush() { h.flushed = true }
func (h *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h.err != nil {
		return nil, nil, h.err
	}
	h.hijacked = true
	return nil, nil, nil
}

type plainAuditWriter struct{ called bool }

func (w *plainAuditWriter) Record(context.Context, database.Executor, string, string, string) error {
	w.called = true
	return nil
}

type changeAuditWriter struct {
	called bool
	oldB   []byte
	newB   []byte
}

func (w *changeAuditWriter) Record(context.Context, database.Executor, string, string, string) error {
	return nil
}
func (w *changeAuditWriter) RecordChange(_ context.Context, _ database.Executor, _, _, _ string, o, n []byte) error {
	w.called = true
	w.oldB, w.newB = o, n
	return nil
}

func TestStatusRecorderAndRecordVersionMax(t *testing.T) {
	base := &hijackRecorder{ResponseRecorder: httptest.NewRecorder()}
	rec := &statusRecorder{ResponseWriter: base}
	if rec.Unwrap() != base {
		t.Fatal("Unwrap mismatch")
	}
	rec.Flush()
	if !base.flushed || !rec.wroteHeader || rec.status != http.StatusOK {
		t.Fatalf("unexpected Flush state: flushed=%v wroteHeader=%v status=%d", base.flushed, rec.wroteHeader, rec.status)
	}
	// Duplicate WriteHeader is ignored.
	rec.WriteHeader(http.StatusCreated)
	if rec.status != http.StatusOK {
		t.Fatalf("duplicate WriteHeader overwrote status: %d", rec.status)
	}
	if _, err := rec.Write([]byte("ok")); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	if _, _, err := rec.Hijack(); err != nil {
		t.Fatalf("Hijack failed: %v", err)
	}
	if _, err := rec.Write([]byte("after")); !errors.Is(err, http.ErrHijacked) {
		t.Fatalf("expected ErrHijacked after hijack, got %v", err)
	}
	rec.Flush() // no-op after hijack
	rec.WriteHeader(http.StatusBadRequest)

	// RecordVersion plain and detailed writers.
	pw := &plainAuditWriter{}
	if err := RecordVersion(context.Background(), nil, pw, "1", "update", "post", 1, 2); err != nil || !pw.called {
		t.Fatalf("plain RecordVersion failed: called=%v err=%v", pw.called, err)
	}
	cw := &changeAuditWriter{}
	if err := RecordVersion(context.Background(), nil, cw, "1", "update", "post", 1, 2); err != nil || !cw.called {
		t.Fatalf("change RecordVersion failed: called=%v err=%v", cw.called, err)
	}
	if string(cw.oldB) != `{"version":1}` || string(cw.newB) != `{"version":2}` {
		t.Fatalf("unexpected diffs: old=%s new=%s", cw.oldB, cw.newB)
	}

	// VerifyAuditChain requires tenant scope when configured.
	svc := Service{Store: auditstore.Store{Dialect: database.SQLite}, RequireTenantScope: true}
	if _, err := svc.VerifyAuditChain(context.Background(), ""); !errors.Is(err, tenant.ErrMissingScope) {
		t.Fatalf("expected ErrMissingScope, got %v", err)
	}

	// VerifyAuditChain against a fresh in-memory SQLite DB with minimal schema.
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, _ = db.Exec(`CREATE TABLE audit_logs (id TEXT PRIMARY KEY, action TEXT, target TEXT, created_at TEXT, tenant_id TEXT, seq INTEGER, prev_hash TEXT, hash TEXT, payload TEXT, actor_id TEXT, actor_type TEXT, details TEXT)`)
	svc.DB = db
	svc.RequireTenantScope = false
	scope, err := tenant.NewScope("t1", "t1")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)
	_, _ = svc.VerifyAuditChain(ctx, "")
}
