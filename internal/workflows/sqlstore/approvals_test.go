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

func TestSQLiteApprovalStoreContract(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "approvals-contract.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	runApprovalStoreContract(t, sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true})
}

func TestPostgresApprovalStoreContract(t *testing.T) {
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
	runApprovalStoreContract(t, sqlstore.Store{DB: db, Dialect: database.Postgres, RequireTenantScope: true})
}

func TestMySQLApprovalStoreContract(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	runApprovalStoreContract(t, sqlstore.Store{DB: db, Dialect: database.MySQL, RequireTenantScope: true})
}

func runApprovalStoreContract(t *testing.T, store sqlstore.Store) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Millisecond)
	suffix := fmt.Sprintf("_%d", now.UnixNano())
	scopeA, _ := tenant.NewScope("app-a"+suffix, "app-a"+suffix)
	scopeB, _ := tenant.NewScope("app-b"+suffix, "app-b"+suffix)
	ctxA := tenant.WithScope(context.Background(), scopeA)
	ctxB := tenant.WithScope(context.Background(), scopeB)

	// Missing tenant context fails closed on all approval operations.
	unscoped := context.Background()
	if _, _, err := store.CreateOrGetApproval(unscoped, workflows.Approval{ID: "wfa_fail"}); err == nil {
		t.Fatal("CreateOrGetApproval without tenant scope should fail")
	}
	if _, err := store.GetApproval(unscoped, "wfa_fail"); err == nil {
		t.Fatal("GetApproval without tenant scope should fail")
	}
	if _, err := store.ListApprovals(unscoped, workflows.ListApprovalsFilter{}); err == nil {
		t.Fatal("ListApprovals without tenant scope should fail")
	}
	if _, _, _, _, err := store.RecordApprovalDecision(unscoped, workflows.RecordDecisionParams{ApprovalID: "wfa_fail"}); err == nil {
		t.Fatal("RecordApprovalDecision without tenant scope should fail")
	}
	if _, err := store.ExpireDueApprovals(unscoped, now); err == nil {
		t.Fatal("ExpireDueApprovals without tenant scope should fail")
	}

	// Create underlying runs in Tenant A.
	runApprove, _, err := store.CreateRun(ctxA, workflows.Run{
		ID: "wfr_a" + suffix, WorkflowID: "expense", Status: workflows.StatusWaitingApproval,
		PayloadJSON: "{}", StateJSON: "{}", CurrentStepIndex: 0, CurrentStepID: "gate1",
		NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	runReject, _, err := store.CreateRun(ctxA, workflows.Run{
		ID: "wfr_r" + suffix, WorkflowID: "expense", Status: workflows.StatusWaitingApproval,
		PayloadJSON: "{}", StateJSON: "{}", CurrentStepIndex: 0, CurrentStepID: "gate1",
		NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	runTimeout, _, err := store.CreateRun(ctxA, workflows.Run{
		ID: "wfr_t" + suffix, WorkflowID: "expense", Status: workflows.StatusWaitingApproval,
		PayloadJSON: "{}", StateJSON: "{}", CurrentStepIndex: 0, CurrentStepID: "gate1",
		NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}

	// CreateOrGetApproval is idempotent by (tenant_id, run_id, step_id).
	a1, created, err := store.CreateOrGetApproval(ctxA, workflows.Approval{
		ID:                     "wfa_a" + suffix,
		RunID:                  runApprove.ID,
		WorkflowID:             "expense",
		StepIndex:              0,
		StepID:                 "gate1",
		Title:                  "Approve Expense A",
		Summary:                map[string]any{"amount": "500.00"},
		ApproverRoles:          []string{"manager"},
		MinApprovals:           2,
		Status:                 workflows.ApprovalPending,
		RequireCommentOnReject: true,
		CreatedAt:              now,
		UpdatedAt:              now,
	})
	if err != nil || !created {
		t.Fatalf("CreateOrGetApproval a1 created=%v err=%v", created, err)
	}
	dup, dupCreated, err := store.CreateOrGetApproval(ctxA, workflows.Approval{
		ID: "wfa_a_dup" + suffix, RunID: runApprove.ID, WorkflowID: "expense",
		StepIndex: 0, StepID: "gate1", Title: "Dup", ApproverRoles: []string{"manager"},
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || dupCreated || dup.ID != a1.ID {
		t.Fatalf("duplicate CreateOrGetApproval got id=%s created=%v err=%v", dup.ID, dupCreated, err)
	}

	// Tenant B cannot see or decide Tenant A's approval.
	if _, err := store.GetApproval(ctxB, a1.ID); !errors.Is(err, workflows.ErrApprovalNotFound) {
		t.Fatalf("cross-tenant GetApproval = %v, want ErrApprovalNotFound", err)
	}
	if listB, err := store.ListApprovals(ctxB, workflows.ListApprovalsFilter{}); err != nil || len(listB) != 0 {
		t.Fatalf("cross-tenant ListApprovals = %+v err=%v", listB, err)
	}

	// ListApprovals filters cleanly.
	filtered, err := store.ListApprovals(ctxA, workflows.ListApprovalsFilter{
		Status: workflows.ApprovalPending, WorkflowID: "expense", RunID: runApprove.ID, Limit: 10,
	})
	if err != nil || len(filtered) != 1 || filtered[0].ID != a1.ID {
		t.Fatalf("filtered ListApprovals = %+v err=%v", filtered, err)
	}

	// RecordApprovalDecision: forbidden, stale version, quorum 1/2, dup voter, idempotency, quorum 2/2.
	mgr1 := workflows.ApproverPrincipal{UserID: "u1", Role: "manager"}
	mgr2 := workflows.ApproverPrincipal{UserID: "u2", Role: "manager"}
	viewer := workflows.ApproverPrincipal{UserID: "u0", Role: "viewer"}

	if _, _, _, _, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: a1.ID, Principal: viewer, Decision: workflows.ApprovalDecisionApprove, ExpectedVersion: a1.Version, Now: now,
	}); !errors.Is(err, workflows.ErrApprovalForbidden) {
		t.Fatalf("expected ErrApprovalForbidden, got %v", err)
	}
	if _, _, _, _, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: a1.ID, Principal: mgr1, Decision: workflows.ApprovalDecisionApprove, ExpectedVersion: 99, Now: now,
	}); !errors.Is(err, workflows.ErrApprovalVersionConflict) {
		t.Fatalf("expected ErrApprovalVersionConflict, got %v", err)
	}

	mid, _, midRun, rec, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: a1.ID, Principal: mgr1, Decision: workflows.ApprovalDecisionApprove,
		Comment: "v1", ExpectedVersion: a1.Version, IdempotencyKey: "k1" + suffix, NextStepID: "gate2", Now: now,
	})
	if err != nil || !rec || mid.Status != workflows.ApprovalPending || mid.ApprovedCount != 1 || midRun.Status != workflows.StatusWaitingApproval {
		t.Fatalf("1st approve mid=%+v run=%+v rec=%v err=%v", mid, midRun, rec, err)
	}

	// Idempotent replay with same key & decision returns recorded=false cleanly.
	_, _, _, recReplay, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: a1.ID, Principal: mgr1, Decision: workflows.ApprovalDecisionApprove,
		Comment: "v1", ExpectedVersion: a1.Version, IdempotencyKey: "k1" + suffix, Now: now,
	})
	if err != nil || recReplay {
		t.Fatalf("idempotent replay rec=%v err=%v", recReplay, err)
	}
	// Conflict key on different decision.
	if _, _, _, _, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: a1.ID, Principal: mgr1, Decision: workflows.ApprovalDecisionReject,
		Comment: "no", ExpectedVersion: mid.Version, IdempotencyKey: "k1" + suffix, Now: now,
	}); !errors.Is(err, workflows.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}
	// Same user cannot vote twice with a new key.
	if _, _, _, _, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: a1.ID, Principal: mgr1, Decision: workflows.ApprovalDecisionApprove,
		Comment: "again", ExpectedVersion: mid.Version, IdempotencyKey: "k1b" + suffix, Now: now,
	}); !errors.Is(err, workflows.ErrApprovalAlreadyDecided) {
		t.Fatalf("expected ErrApprovalAlreadyDecided, got %v", err)
	}

	// Second manager completes quorum -> resumes run!
	finalApp, _, resumedRun, rec2, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: a1.ID, Principal: mgr2, Decision: workflows.ApprovalDecisionApprove,
		Comment: "v2", ExpectedVersion: mid.Version, NextStepID: "gate2", Now: now,
	})
	if err != nil || !rec2 || finalApp.Status != workflows.ApprovalApproved || resumedRun.Status != workflows.StatusPending || len(finalApp.Decisions) != 2 {
		t.Fatalf("2nd approve final=%+v run=%+v err=%v", finalApp, resumedRun, err)
	}

	// Rejection requires comment and cancels run.
	aRej, _, err := store.CreateOrGetApproval(ctxA, workflows.Approval{
		ID: "wfa_r" + suffix, RunID: runReject.ID, WorkflowID: "expense", StepIndex: 0, StepID: "gate1",
		Title: "Reject Test", ApproverRoles: []string{"manager"}, MinApprovals: 1,
		Status: workflows.ApprovalPending, RequireCommentOnReject: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: aRej.ID, Principal: mgr1, Decision: workflows.ApprovalDecisionReject, Comment: " ", Now: now,
	}); !errors.Is(err, workflows.ErrApprovalCommentRequired) {
		t.Fatalf("expected ErrApprovalCommentRequired, got %v", err)
	}
	rejDone, _, rejRun, _, err := store.RecordApprovalDecision(ctxA, workflows.RecordDecisionParams{
		ApprovalID: aRej.ID, Principal: mgr1, Decision: workflows.ApprovalDecisionReject, Comment: "denied", Now: now,
	})
	if err != nil || rejDone.Status != workflows.ApprovalRejected || rejRun.Status != workflows.StatusCancelled {
		t.Fatalf("reject done=%+v run=%+v err=%v", rejDone, rejRun, err)
	}

	// Timeout escalation & expiration.
	past := now.Add(-time.Minute)
	runEsc, _, _ := store.CreateRun(ctxA, workflows.Run{
		ID: "wfr_e" + suffix, WorkflowID: "expense", Status: workflows.StatusWaitingApproval,
		PayloadJSON: "{}", StateJSON: "{}", CurrentStepIndex: 0, CurrentStepID: "gate1",
		NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	_, _, err = store.CreateOrGetApproval(ctxA, workflows.Approval{
		ID: "wfa_e" + suffix, RunID: runEsc.ID, WorkflowID: "expense", StepIndex: 0, StepID: "gate1",
		Title: "Escalate Me", ApproverRoles: []string{"editor"}, OnTimeout: "escalate",
		EscalateRoles: []string{"admin"}, ExpiresAt: &past, Status: workflows.ApprovalPending,
		RequireCommentOnReject: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = store.CreateOrGetApproval(ctxA, workflows.Approval{
		ID: "wfa_t" + suffix, RunID: runTimeout.ID, WorkflowID: "expense", StepIndex: 0, StepID: "gate1",
		Title: "Expire Me", ApproverRoles: []string{"editor"}, OnTimeout: "reject",
		ExpiresAt: &past, Status: workflows.ApprovalPending,
		RequireCommentOnReject: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := store.ExpireDueApprovals(ctxA, now)
	if err != nil || len(res) != 2 {
		t.Fatalf("ExpireDueApprovals res=%+v err=%v", res, err)
	}
}

func TestListApprovalsOffsetPaginatesAllPendingRows(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "approvals-pages.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	store := sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: false}
	now := time.Now().UTC()
	const total = 205
	for i := 0; i < total; i++ {
		if _, _, err := store.CreateOrGetApproval(ctx, workflows.Approval{
			ID:            fmt.Sprintf("wfa_page_%03d", i),
			RunID:         fmt.Sprintf("wfr_page_%03d", i),
			WorkflowID:    "expense",
			StepID:        "gate",
			Title:         "Pending",
			ApproverRoles: []string{"editor"},
			Status:        workflows.ApprovalPending,
			Version:       1,
			CreatedAt:     now.Add(time.Duration(i) * time.Second),
			UpdatedAt:     now.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	seen := make(map[string]bool)
	for offset := 0; ; offset += 200 {
		page, err := store.ListApprovals(ctx, workflows.ListApprovalsFilter{
			Status: workflows.ApprovalPending,
			Limit:  200,
			Offset: offset,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page {
			if seen[item.ID] {
				t.Fatalf("duplicate approval across pages: %s", item.ID)
			}
			seen[item.ID] = true
		}
		if len(page) < 200 {
			break
		}
	}
	if len(seen) != total {
		t.Fatalf("paginated approvals = %d, want %d", len(seen), total)
	}
}
