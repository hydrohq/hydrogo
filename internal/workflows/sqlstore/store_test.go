package sqlstore_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/testmysql"
	"github.com/hydrohq/hydrogo/internal/workflows"
	"github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestSQLiteWorkflowStoreTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "wf-tenant.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	runWorkflowStoreContract(t, sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true})
}

func TestPostgresWorkflowStoreTenantIsolation(t *testing.T) {
	dsn := os.Getenv("HYDRO_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("HYDRO_TEST_POSTGRES_URL is not set")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, database.Postgres, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.Postgres, migrations.FS); err != nil {
		t.Fatal(err)
	}
	runWorkflowStoreContract(t, sqlstore.Store{DB: db, Dialect: database.Postgres, RequireTenantScope: true})
}

func TestMySQLWorkflowStoreTenantIsolation(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	runWorkflowStoreContract(t, sqlstore.Store{DB: db, Dialect: database.MySQL, RequireTenantScope: true})
}

func runWorkflowStoreContract(t *testing.T, store sqlstore.Store) {
	t.Helper()
	now := time.Now().UTC()
	suffix := fmt.Sprintf("_%d", now.UnixNano())
	tenantA := "tenant-a" + suffix
	tenantB := "tenant-b" + suffix
	sharedEvt := "evt-shared" + suffix

	scopeA, err := tenant.NewScope(tenantA, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	scopeB, err := tenant.NewScope(tenantB, tenantB)
	if err != nil {
		t.Fatal(err)
	}
	ctxA := tenant.WithScope(context.Background(), scopeA)
	ctxB := tenant.WithScope(context.Background(), scopeB)

	// Missing tenant context must fail closed.
	if _, _, err := store.CreateRun(context.Background(), workflows.Run{
		ID: "wfr_fail" + suffix, WorkflowID: "wf", Status: workflows.StatusPending, PayloadJSON: "{}", StateJSON: "{}", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}); err == nil {
		t.Fatal("expected error without tenant context")
	}

	runA, created, err := store.CreateRun(ctxA, workflows.Run{
		ID: "wfr_a1" + suffix, WorkflowID: "welcome", TriggerEventID: sharedEvt, Status: workflows.StatusPending,
		PayloadJSON: `{"a":1}`, StateJSON: "{}", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || !created {
		t.Fatalf("CreateRun A created=%v err=%v", created, err)
	}

	// Tenant B with same trigger_event_id gets its own isolated run.
	runB, created, err := store.CreateRun(ctxB, workflows.Run{
		ID: "wfr_b1" + suffix, WorkflowID: "welcome", TriggerEventID: sharedEvt, Status: workflows.StatusPending,
		PayloadJSON: `{"b":1}`, StateJSON: "{}", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || !created {
		t.Fatalf("CreateRun B created=%v err=%v", created, err)
	}

	// Cross-tenant read must return ErrRunNotFound.
	if _, err := store.GetRun(ctxB, runA.ID); !errors.Is(err, workflows.ErrRunNotFound) {
		t.Fatalf("expected ErrRunNotFound for cross-tenant GetRun, got %v", err)
	}
	listA, err := store.ListRuns(ctxA, workflows.ListRunsFilter{})
	if err != nil || len(listA) != 1 || listA[0].ID != runA.ID {
		t.Fatalf("ListRuns A = %+v err=%v", listA, err)
	}
	listB, err := store.ListRuns(ctxB, workflows.ListRunsFilter{})
	if err != nil || len(listB) != 1 || listB[0].ID != runB.ID {
		t.Fatalf("ListRuns B = %+v err=%v", listB, err)
	}

	// Idempotent duplicate trigger_event_id in same tenant returns existing run with created=false.
	dupA, dupCreated, err := store.CreateRun(ctxA, workflows.Run{
		ID: "wfr_a_dup" + suffix, WorkflowID: "welcome", TriggerEventID: sharedEvt, Status: workflows.StatusPending,
		PayloadJSON: `{"a":99}`, StateJSON: "{}", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || dupCreated || dupA.ID != runA.ID {
		t.Fatalf("expected idempotent reuse of %s, got id=%s created=%v err=%v", runA.ID, dupA.ID, dupCreated, err)
	}

	// Filter ListRuns by WorkflowID + Status + Limit.
	filteredA, err := store.ListRuns(ctxA, workflows.ListRunsFilter{WorkflowID: "welcome", Status: workflows.StatusPending, Limit: 5})
	if err != nil || len(filteredA) != 1 || filteredA[0].ID != runA.ID {
		t.Fatalf("filtered ListRuns A = %+v err=%v", filteredA, err)
	}
	noneA, err := store.ListRuns(ctxA, workflows.ListRunsFilter{WorkflowID: "other_flow", Status: workflows.StatusFailed, Limit: 5})
	if err != nil || len(noneA) != 0 {
		t.Fatalf("expected 0 unmatched runs, got %+v err=%v", noneA, err)
	}

	// ReplayRun rejects non-failed runs cleanly.
	if _, err := store.ReplayRun(ctxA, runA.ID, now); !errors.Is(err, workflows.ErrRunNotReplayable) {
		t.Fatalf("expected ErrRunNotReplayable for pending run, got %v", err)
	}

	// ClaimDueRun grants an exclusive lease; active lease blocks second worker until expiry.
	claimed, tok1, ok, err := store.ClaimDueRun(ctxA, "worker-1", now, 30*time.Second)
	if err != nil || !ok || claimed.ID != runA.ID || tok1 == "" {
		t.Fatalf("ClaimDueRun worker-1 ok=%v err=%v claimed=%+v", ok, err, claimed)
	}
	if _, _, ok2, err := store.ClaimDueRun(ctxA, "worker-2", now.Add(10*time.Second), 30*time.Second); err != nil || ok2 {
		t.Fatalf("expected active lease to block worker-2, ok2=%v err=%v", ok2, err)
	}

	// Reclaim after lease expiration yields a fresh token; stale token must fail CheckpointRun.
	reclaimed, tok2, ok, err := store.ClaimDueRun(ctxA, "worker-2", now.Add(45*time.Second), 30*time.Second)
	if err != nil || !ok || reclaimed.ID != runA.ID || tok2 == tok1 {
		t.Fatalf("reclaim after lease expiry failed: ok=%v tok1=%q tok2=%q err=%v", ok, tok1, tok2, err)
	}
	finished := now.Add(46 * time.Second)
	if err := store.CheckpointRun(ctxA, runA.ID, "worker-1", tok1, workflows.StatusFailed, 1, "step_2", `{"s1":true}`, finished, 2, "stale boom", &finished); !errors.Is(err, workflows.ErrLeaseLost) {
		t.Fatalf("expected ErrLeaseLost on stale token, got %v", err)
	}

	// UpsertStep creates and updates step rows ordered by step_index.
	step1Done := now.Add(45 * time.Second)
	if err := store.UpsertStep(ctxA, workflows.StepExecution{
		ID: "wfs_1" + suffix, RunID: runA.ID, StepIndex: 0, StepID: "step_1", Action: "mail.send",
		Status: workflows.StatusCompleted, Attempt: 1, OutputJSON: `{"ok":true}`, StartedAt: now, FinishedAt: &step1Done,
	}); err != nil {
		t.Fatalf("UpsertStep 1: %v", err)
	}
	if err := store.UpsertStep(ctxA, workflows.StepExecution{
		ID: "wfs_2" + suffix, RunID: runA.ID, StepIndex: 1, StepID: "step_2", Action: "http.post",
		Status: workflows.StatusWaiting, Attempt: 1, OutputJSON: `{}`, LastError: "retry-1", StartedAt: now,
	}); err != nil {
		t.Fatalf("UpsertStep 2 insert: %v", err)
	}
	if err := store.UpsertStep(ctxA, workflows.StepExecution{
		ID: "wfs_2_dup" + suffix, RunID: runA.ID, StepIndex: 1, StepID: "step_2", Action: "http.post",
		Status: workflows.StatusFailed, Attempt: 2, OutputJSON: `{"code":500}`, LastError: "down", StartedAt: now, FinishedAt: &finished,
	}); err != nil {
		t.Fatalf("UpsertStep 2 update: %v", err)
	}
	steps, err := store.ListSteps(ctxA, runA.ID)
	if err != nil || len(steps) != 2 || steps[0].StepID != "step_1" || steps[1].Attempt != 2 || steps[1].Status != workflows.StatusFailed {
		t.Fatalf("ListSteps = %+v err=%v", steps, err)
	}

	// Valid worker token checkpoints run as failed, then ReplayRun resets status to pending.
	if err := store.CheckpointRun(ctxA, runA.ID, "worker-2", tok2, workflows.StatusFailed, 1, "step_2", `{"step_1":{"ok":true}}`, finished, 2, "down", &finished); err != nil {
		t.Fatalf("CheckpointRun failed: %v", err)
	}
	replayed, err := store.ReplayRun(ctxA, runA.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("ReplayRun: %v", err)
	}
	if replayed.Status != workflows.StatusPending || replayed.CurrentStepIndex != 1 || replayed.Attempts != 0 || replayed.StateJSON != `{"step_1":{"ok":true}}` {
		t.Fatalf("unexpected replayed run: %+v", replayed)
	}
}

func TestWorkflowStoreFailClosedAndErrors(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "wf-errors.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	unconfigured := sqlstore.Store{}
	if _, err := unconfigured.GetRun(ctx, "x"); err == nil {
		t.Fatal("expected error for nil DB")
	}

	scoped := sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	now := time.Now().UTC()
	if _, err := scoped.GetRun(ctx, "missing"); err == nil {
		t.Fatal("GetRun without tenant scope should fail")
	}
	if _, err := scoped.ListRuns(ctx, workflows.ListRunsFilter{}); err == nil {
		t.Fatal("ListRuns without tenant scope should fail")
	}
	if _, err := scoped.ListSteps(ctx, "missing"); err == nil {
		t.Fatal("ListSteps without tenant scope should fail")
	}
	if _, _, _, err := scoped.ClaimDueRun(ctx, "w1", now, time.Minute); err == nil {
		t.Fatal("ClaimDueRun without tenant scope should fail")
	}
	if err := scoped.UpsertStep(ctx, workflows.StepExecution{}); err == nil {
		t.Fatal("UpsertStep without tenant scope should fail")
	}
	if err := scoped.CheckpointRun(ctx, "id", "w", "t", workflows.StatusFailed, 0, "s", "{}", now, 1, "e", nil); err == nil {
		t.Fatal("CheckpointRun without tenant scope should fail")
	}
	if _, err := scoped.ReplayRun(ctx, "missing", now); err == nil {
		t.Fatal("ReplayRun without tenant scope should fail")
	}

	scope, _ := tenant.NewScope("t_err", "t_err")
	tCtx := tenant.WithScope(ctx, scope)
	if _, err := scoped.ReplayRun(tCtx, "does-not-exist", now); !errors.Is(err, workflows.ErrRunNotFound) {
		t.Fatalf("expected ErrRunNotFound for ReplayRun on missing ID, got %v", err)
	}
}
