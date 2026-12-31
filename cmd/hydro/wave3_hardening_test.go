package main

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/telemetry"
	"github.com/hydrohq/hydrogo/internal/workflows"
	workflowstore "github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
	"github.com/hydrohq/hydrogo/migrations"
)

func openWave3SQLite(t *testing.T) *sql.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "hydro.db")
	db, err := database.OpenWithOptions(context.Background(), database.SQLite, dbPath, database.OpenOptions{MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(context.Background(), db, database.SQLite, migrations.FS); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return db
}

func TestWave3OpsAlarmsDeadLetterQuery(t *testing.T) {
	db := openWave3SQLite(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	app := &serveApp{db: db, cfg: config.Config{Database: config.Database{Dialect: database.SQLite}}}
	insert := `INSERT INTO jobs (id, type, payload, available_at, created_at, attempts, dead_lettered) VALUES (?, ?, '{}', ?, ?, 0, ?)`

	hasDeadLetter := func() bool {
		for _, alarm := range app.evaluateOperationalAlarms(ctx, false) {
			if alarm.Code == "jobs_dead_lettered" {
				return true
			}
		}
		return false
	}

	// Non-dead-lettered and ext_cron dead-lettered jobs must NOT trigger alarm.
	for _, row := range []struct {
		id, jobType string
		deadLetter  int
	}{
		{"j-live", "email", 0},
		{"j-ext-dead", "ext_cron", 1},
	} {
		if _, err := db.ExecContext(ctx, insert, row.id, row.jobType, now, now, row.deadLetter); err != nil {
			t.Fatalf("insert job %s: %v", row.id, err)
		}
	}
	if hasDeadLetter() {
		t.Fatal("expected no jobs_dead_lettered alarm for live or ext_cron jobs")
	}

	// A real dead-lettered job MUST trigger jobs_dead_lettered alarm.
	if _, err := db.ExecContext(ctx, insert, "j-dead-1", "webhook", now, now, 1); err != nil {
		t.Fatalf("insert dead-letter job: %v", err)
	}
	if !hasDeadLetter() {
		t.Fatal("expected jobs_dead_lettered alarm when dead_lettered = 1 exists")
	}
}

func TestWave3TelemetryEnvLockAndSendPingNoop(t *testing.T) {
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "hydro.db")
	t.Setenv("HYDRO_TELEMETRY", "false")

	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	app := &serveApp{cfg: config.Config{Database: config.Database{Dialect: database.SQLite, DSN: dbPath}}}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/system/telemetry", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithUser(req.Context(), &auth.User{ID: "admin-1", Role: auth.RoleAdmin, Active: true}))
	rec := httptest.NewRecorder()
	app.adminSystemTelemetrySetHandler(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when telemetry is env-locked, got %d: %s", rec.Code, rec.Body.String())
	}

	t.Setenv("HYDRO_TELEMETRY", "0")
	if err := telemetry.SendPing(context.Background(), srv.Client(), srv.URL, telemetry.PingPayload{}); err != nil {
		t.Fatalf("expected nil error when disabled, got %v", err)
	}
	if called {
		t.Fatal("expected telemetry.SendPing to be a no-op when HYDRO_TELEMETRY=0")
	}
}

func TestWave3NonAdminApprovalAndCommentPreservation(t *testing.T) {
	db := openWave3SQLite(t)
	ctx := context.Background()
	store := workflowstore.Store{DB: db, Dialect: database.SQLite}
	now := time.Now().UTC()

	run := workflows.Run{
		ID:          "run-1",
		WorkflowID:  "wf-1",
		Status:      workflows.StatusWaiting,
		PayloadJSON: "{}",
		StateJSON:   "{}",
		NextRunAt:   now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if _, _, err := store.CreateRun(ctx, run); err != nil {
		t.Fatalf("create run: %v", err)
	}
	expires := now.Add(time.Hour)
	approval, _, err := store.CreateOrGetApproval(ctx, workflows.Approval{
		ID:            "apr-1",
		RunID:         run.ID,
		WorkflowID:    run.WorkflowID,
		StepID:        "step-approve",
		Status:        workflows.ApprovalPending,
		Title:         "Approve invoice",
		ApproverRoles: []string{string(auth.RoleEditor)},
		MinApprovals:  2,
		ExpiresAt:     &expires,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
	if err != nil {
		t.Fatalf("create approval: %v", err)
	}

	app := &serveApp{workflowStore: store}
	editor := &auth.User{
		ID:                  "ed-1",
		Email:               "editor@example.test",
		Role:                auth.RoleEditor,
		Active:              true,
		PermissionOverrides: map[string]bool{auth.PermissionOperations: true},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/approvals", nil)
	req = req.WithContext(auth.WithUser(req.Context(), editor))
	rec := httptest.NewRecorder()
	app.adminApprovalsListHandler(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), approval.ID) {
		t.Fatalf("expected editor to list eligible approval, got %d: %s", rec.Code, rec.Body.String())
	}

	// First decision with comment
	first, _, _, _, err := store.RecordApprovalDecision(ctx, workflows.RecordDecisionParams{
		ApprovalID:      approval.ID,
		Decision:        workflows.ApprovalDecisionApprove,
		Comment:         "Verified amounts",
		ExpectedVersion: approval.Version,
		Principal:       workflows.ApproverPrincipal{UserID: "ed-1", Role: string(auth.RoleEditor)},
		Now:             now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("first decision failed: %v", err)
	}
	// Second decision with empty comment must preserve first comment
	updated, _, _, _, err := store.RecordApprovalDecision(ctx, workflows.RecordDecisionParams{
		ApprovalID:      approval.ID,
		Decision:        workflows.ApprovalDecisionApprove,
		Comment:         "   ",
		ExpectedVersion: first.Version,
		Principal:       workflows.ApproverPrincipal{UserID: "ed-2", Role: string(auth.RoleEditor)},
		Now:             now.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("second decision failed: %v", err)
	}
	if updated.Comment != "Verified amounts" {
		t.Fatalf("expected existing comment to be preserved, got %q", updated.Comment)
	}
}

func TestWave3AuditVerifyAnchorEmptyDBFails(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "audit.db")
	if err := runMigrate([]string{"--database-dialect", "sqlite", "--database-dsn", dbPath}, true, &bytes.Buffer{}); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	var out, errBuf bytes.Buffer
	err := auditCommand([]string{"verify", "--anchor", "tenant-a:1:deadbeef", "--database-dialect", "sqlite", "--database-dsn", dbPath}, &out, &errBuf)
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected audit verify --anchor on empty DB to fail, got err=%v out=%s", err, out.String())
	}
}

func TestWave3ContentTypeDiffDetectsDrift(t *testing.T) {
	baseDir := t.TempDir()
	curDir := t.TempDir()
	baseYAML := "id: notes\nlabel: Notes\nfields:\n  - {id: title, label: Title, kind: text}\n"
	curYAML := "id: notes\nlabel: Notes\nfields:\n  - {id: title, label: Title, kind: text}\n  - {id: body, label: Body, kind: textarea}\n"
	if err := os.WriteFile(filepath.Join(baseDir, "notes.yaml"), []byte(baseYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(curDir, "notes.yaml"), []byte(curYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if err := contentTypeCommand([]string{"diff", "--dir", baseDir, "--against", baseDir}, &out, &errBuf); err != nil {
		t.Fatalf("expected identical dirs to have no drift, got %v (%s)", err, out.String())
	}
	out.Reset()
	err := contentTypeCommand([]string{"diff", "--dir", curDir, "--against", baseDir}, &out, &errBuf)
	if err == nil || !strings.Contains(out.String(), "notes.body added") {
		t.Fatalf("expected drift error with notes.body added, got err=%v out=%s", err, out.String())
	}
}
