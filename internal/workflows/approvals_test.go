package workflows_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/workflows"
	"github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
	"github.com/hydrohq/hydrogo/migrations"
)

func openApprovalTestDB(t *testing.T) sqlstore.Store {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "approvals.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return sqlstore.Store{DB: db, Dialect: database.SQLite}
}

func TestApprovalDefinitionValidation(t *testing.T) {
	if err := (workflows.Definition{
		ID:      "invalid_approval",
		Trigger: workflows.Trigger{Manual: true},
		Steps:   []workflows.Step{{ID: "s1", Action: "approval"}},
	}).Validate(); err == nil {
		t.Fatal("expected error when approval step has no approver selectors")
	}

	if err := (workflows.Definition{
		ID:      "bad_escalate",
		Trigger: workflows.Trigger{Manual: true},
		Steps: []workflows.Step{{
			ID: "s1", Action: "approval", ApproverRoles: []string{"editor"},
			OnTimeout: "escalate",
		}},
	}).Validate(); err == nil {
		t.Fatal("expected error when on_timeout=escalate misses timeout or escalate_roles")
	}

	if err := (workflows.Definition{
		ID:      "valid_approval",
		Trigger: workflows.Trigger{Manual: true},
		Steps: []workflows.Step{{
			ID: "s1", Action: "approval",
			ApproverRoles:       []string{"editor"},
			ApproverPermissions: []string{"admin.operations.manage"},
			MinApprovals:        2,
			Timeout:             "48h",
			OnTimeout:           "escalate",
			EscalateRoles:       []string{"admin"},
			TitleTemplate:       "Approve expense {{ event.code }}",
			SummaryFields:       []string{"amount", "event.requester"},
		}},
	}).Validate(); err != nil {
		t.Fatalf("unexpected validation failure: %v", err)
	}
}

func TestSequentialMultiTierApprovalAndResumption(t *testing.T) {
	store := openApprovalTestDB(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	var (
		requestedIDs []string
		decidedIDs   []string
		finalizedBy  string
	)
	engine := workflows.Engine{
		Store:     store,
		Approvals: store,
		Now:       func() time.Time { return now },
		Definitions: []workflows.Definition{{
			ID:      "expense_two_tier",
			Name:    "Two-Tier Expense",
			Trigger: workflows.Trigger{Manual: true},
			Steps: []workflows.Step{
				{
					ID:            "coordinator_gate",
					Action:        "approval",
					ApproverRoles: []string{"coordinator"},
					TitleTemplate: "Coordinator review for {{ event.doc }}",
					SummaryFields: []string{"doc", "amount"},
				},
				{
					ID:            "manager_gate",
					Action:        "approval",
					ApproverRoles: []string{"manager"},
					TitleTemplate: "Manager review after {{ steps.coordinator_gate.decided_by }}",
					SummaryFields: []string{"doc", "amount"},
				},
				{
					ID:      "finalize",
					Action:  "go.handler",
					Handler: "record_final",
					Input: map[string]any{
						"by": "{{ steps.manager_gate.decided_by }}",
					},
				},
			},
		}},
		Actions: workflows.ActionExecutor{
			GoActions: staticGoResolver{fn: func(ctx context.Context, input map[string]any) (map[string]any, error) {
				finalizedBy, _ = input["by"].(string)
				return map[string]any{"done": true}, nil
			}},
		},
		OnApprovalRequested: func(_ context.Context, _ workflows.Run, a workflows.Approval) {
			requestedIDs = append(requestedIDs, a.ID)
		},
		OnApprovalDecided: func(_ context.Context, _ workflows.Run, a workflows.Approval, _ workflows.ApprovalDecision) {
			decidedIDs = append(decidedIDs, a.ID)
		},
	}

	ctx := context.Background()
	run, _, err := engine.StartRun(ctx, "expense_two_tier", "manual", "", map[string]any{"doc": "EXP-42", "amount": "1250.00"})
	if err != nil {
		t.Fatal(err)
	}

	// First tick hits coordinator_gate and suspends in waiting_approval.
	processed, err := engine.RunOnce(ctx)
	if err != nil || !processed {
		t.Fatalf("RunOnce #1 processed=%v err=%v", processed, err)
	}
	// Another ClaimDueRun / RunOnce must NOT re-claim waiting_approval runs.
	processed, err = engine.RunOnce(ctx)
	if err != nil || processed {
		t.Fatalf("waiting_approval run should not be claimed, processed=%v err=%v", processed, err)
	}
	gotRun, err := store.GetRun(ctx, run.ID)
	if err != nil || gotRun.Status != workflows.StatusWaitingApproval {
		t.Fatalf("run status=%s err=%v", gotRun.Status, err)
	}

	pending, err := store.ListApprovals(ctx, workflows.ListApprovalsFilter{Status: workflows.ApprovalPending})
	if err != nil || len(pending) != 1 {
		t.Fatalf("ListApprovals = %+v err=%v", pending, err)
	}
	firstApp := pending[0]
	if firstApp.Title != "Coordinator review for EXP-42" || firstApp.Summary["amount"] != "1250.00" {
		t.Fatalf("unexpected first approval metadata: %+v", firstApp)
	}

	// Unauthorized role cannot decide.
	if _, _, _, _, err := engine.DecideApproval(ctx, firstApp.ID, workflows.ApproverPrincipal{
		UserID: "usr_viewer", Role: "viewer",
	}, workflows.ApprovalDecisionApprove, "nope", firstApp.Version, "k-unauth"); !errors.Is(err, workflows.ErrApprovalForbidden) {
		t.Fatalf("expected ErrApprovalForbidden, got %v", err)
	}

	// Coordinator approves step 1; run moves back to pending for step 2.
	coordPrincipal := workflows.ApproverPrincipal{UserID: "usr_coord", Role: "coordinator"}
	updated1, _, resumedRun, recorded, err := engine.DecideApproval(ctx, firstApp.ID, coordPrincipal, workflows.ApprovalDecisionApprove, "looks good", firstApp.Version, "k-1")
	if err != nil || !recorded || updated1.Status != workflows.ApprovalApproved || resumedRun.Status != workflows.StatusPending {
		t.Fatalf("coordinator approve: updated=%+v run=%+v recorded=%v err=%v", updated1, resumedRun, recorded, err)
	}

	// Idempotent replay of the exact same Idempotency-Key returns recorded=false cleanly.
	replayed1, _, _, recordedAgain, err := engine.DecideApproval(ctx, firstApp.ID, coordPrincipal, workflows.ApprovalDecisionApprove, "looks good", firstApp.Version, "k-1")
	if err != nil || recordedAgain || replayed1.ID != updated1.ID {
		t.Fatalf("idempotent replay failed: recorded=%v err=%v", recordedAgain, err)
	}
	// Reusing the same Idempotency-Key for a different action must fail with ErrIdempotencyConflict.
	if _, _, _, _, err := engine.DecideApproval(ctx, firstApp.ID, coordPrincipal, workflows.ApprovalDecisionReject, "changed mind", firstApp.Version, "k-1"); !errors.Is(err, workflows.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}

	// Worker advances to manager_gate.
	processed, err = engine.RunOnce(ctx)
	if err != nil || !processed {
		t.Fatalf("RunOnce #2 processed=%v err=%v", processed, err)
	}
	pending2, err := store.ListApprovals(ctx, workflows.ListApprovalsFilter{Status: workflows.ApprovalPending})
	if err != nil || len(pending2) != 1 || pending2[0].StepID != "manager_gate" {
		t.Fatalf("expected manager_gate approval, got %+v err=%v", pending2, err)
	}
	if pending2[0].Title != "Manager review after usr_coord" {
		t.Fatalf("expected step interpolation in title, got %q", pending2[0].Title)
	}

	// Manager approves step 2; run finishes finalize handler.
	_, _, _, _, err = engine.DecideApproval(ctx, pending2[0].ID, workflows.ApproverPrincipal{
		UserID: "usr_mgr", Role: "manager",
	}, workflows.ApprovalDecisionApprove, "approved", pending2[0].Version, "k-2")
	if err != nil {
		t.Fatal(err)
	}
	processed, err = engine.RunOnce(ctx)
	if err != nil || !processed {
		t.Fatalf("RunOnce #3 processed=%v err=%v", processed, err)
	}
	finished, err := store.GetRun(ctx, run.ID)
	if err != nil || finished.Status != workflows.StatusCompleted || finalizedBy != "usr_mgr" {
		t.Fatalf("finished=%+v finalizedBy=%q err=%v", finished, finalizedBy, err)
	}
	if len(requestedIDs) != 2 || len(decidedIDs) != 2 {
		t.Fatalf("unexpected hook counts requested=%d decided=%d", len(requestedIDs), len(decidedIDs))
	}
}

func TestApprovalQuorumRejectionEscalationExpiryAndTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "approvals-iso.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	store := sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}

	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	scopeA, _ := tenant.NewScope("t-a", "t-a")
	scopeB, _ := tenant.NewScope("t-b", "t-b")
	ctxA := tenant.WithScope(ctx, scopeA)
	ctxB := tenant.WithScope(ctx, scopeB)

	engine := workflows.Engine{
		Store:     store,
		Approvals: store,
		Now:       func() time.Time { return now },
		Definitions: []workflows.Definition{
			{
				ID: "quorum_gate", Trigger: workflows.Trigger{Manual: true},
				Steps: []workflows.Step{{
					ID: "dual", Action: "approval",
					ApproverPermissions: []string{"finance.approve"},
					MinApprovals:        2,
				}},
			},
			{
				ID: "escalate_gate", Trigger: workflows.Trigger{Manual: true},
				Steps: []workflows.Step{{
					ID: "lvl1", Action: "approval",
					ApproverRoles: []string{"editor"},
					Timeout:       "1h",
					OnTimeout:     "escalate",
					EscalateRoles: []string{"admin"},
				}},
			},
			{
				ID: "expire_gate", Trigger: workflows.Trigger{Manual: true},
				Steps: []workflows.Step{{
					ID: "exp", Action: "approval",
					ApproverRoles: []string{"editor"},
					Timeout:       "1h",
					OnTimeout:     "reject",
				}},
			},
		},
	}

	// 1. Quorum (min_approvals=2) + duplicate voter check + cross-tenant isolation.
	runQ, _, err := engine.StartRun(ctxA, "quorum_gate", "manual", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = engine.RunOnce(ctxA)
	appsA, err := store.ListApprovals(ctxA, workflows.ListApprovalsFilter{RunID: runQ.ID})
	if err != nil || len(appsA) != 1 {
		t.Fatalf("appsA=%+v err=%v", appsA, err)
	}
	qApp := appsA[0]
	// Cross-tenant read must return ErrApprovalNotFound.
	if _, err := store.GetApproval(ctxB, qApp.ID); !errors.Is(err, workflows.ErrApprovalNotFound) {
		t.Fatalf("expected cross-tenant ErrApprovalNotFound, got %v", err)
	}

	u1 := workflows.ApproverPrincipal{UserID: "fin1", Permissions: map[string]bool{"finance.approve": true}}
	u2 := workflows.ApproverPrincipal{UserID: "fin2", Permissions: map[string]bool{"finance.approve": true}}

	// First vote stays pending (1/2).
	appMid, _, runMid, _, err := engine.DecideApproval(ctxA, qApp.ID, u1, workflows.ApprovalDecisionApprove, "1st", qApp.Version, "")
	if err != nil || appMid.Status != workflows.ApprovalPending || appMid.ApprovedCount != 1 || runMid.Status != workflows.StatusWaitingApproval {
		t.Fatalf("1st quorum vote: app=%+v run=%+v err=%v", appMid, runMid, err)
	}
	// Same user cannot vote twice.
	if _, _, _, _, err := engine.DecideApproval(ctxA, qApp.ID, u1, workflows.ApprovalDecisionApprove, "dup", appMid.Version, ""); !errors.Is(err, workflows.ErrApprovalAlreadyDecided) {
		t.Fatalf("expected ErrApprovalAlreadyDecided, got %v", err)
	}
	// Stale version fails optimistic lock.
	if _, _, _, _, err := engine.DecideApproval(ctxA, qApp.ID, u2, workflows.ApprovalDecisionApprove, "stale", qApp.Version, ""); !errors.Is(err, workflows.ErrApprovalVersionConflict) {
		t.Fatalf("expected ErrApprovalVersionConflict, got %v", err)
	}
	// Second user completes quorum.
	appDone, _, runResumed, _, err := engine.DecideApproval(ctxA, qApp.ID, u2, workflows.ApprovalDecisionApprove, "2nd", appMid.Version, "")
	if err != nil || appDone.Status != workflows.ApprovalApproved || runResumed.Status != workflows.StatusPending {
		t.Fatalf("2nd quorum vote: app=%+v run=%+v err=%v", appDone, runResumed, err)
	}

	// 2. Reject requires comment & cancels run.
	runEsc, _, err := engine.StartRun(ctxA, "escalate_gate", "manual", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	runExp, _, err := engine.StartRun(ctxA, "expire_gate", "manual", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		more, err := engine.RunOnce(ctxA)
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
	}

	// Advance clock past timeout (1h) -> escalate switches approver_roles to ["admin"], expire cancels run.
	now = now.Add(2 * time.Hour)
	changed, err := engine.ExpireDueApprovals(ctxA)
	if err != nil || changed != 2 {
		t.Fatalf("ExpireDueApprovals changed=%d err=%v", changed, err)
	}
	escApps, _ := store.ListApprovals(ctxA, workflows.ListApprovalsFilter{RunID: runEsc.ID})
	if len(escApps) != 1 || escApps[0].Status != workflows.ApprovalPending || len(escApps[0].ApproverRoles) != 1 || escApps[0].ApproverRoles[0] != "admin" {
		t.Fatalf("expected escalated pending approval for admin, got %+v", escApps)
	}
	// Empty comment reject fails; commented reject cancels run.
	adminP := workflows.ApproverPrincipal{UserID: "adm1", Role: "admin", IsAdmin: true}
	if _, _, _, _, err := engine.DecideApproval(ctxA, escApps[0].ID, adminP, workflows.ApprovalDecisionReject, "   ", escApps[0].Version, ""); !errors.Is(err, workflows.ErrApprovalCommentRequired) {
		t.Fatalf("expected ErrApprovalCommentRequired, got %v", err)
	}
	rejApp, _, cancelledRun, _, err := engine.DecideApproval(ctxA, escApps[0].ID, adminP, workflows.ApprovalDecisionReject, "budget freeze", escApps[0].Version, "")
	if err != nil || rejApp.Status != workflows.ApprovalRejected || cancelledRun.Status != workflows.StatusCancelled {
		t.Fatalf("expected rejected/cancelled, got app=%+v run=%+v err=%v", rejApp, cancelledRun, err)
	}

	expRunAfter, _ := store.GetRun(ctxA, runExp.ID)
	expApps, _ := store.ListApprovals(ctxA, workflows.ListApprovalsFilter{RunID: runExp.ID})
	if expRunAfter.Status != workflows.StatusCancelled || len(expApps) != 1 || expApps[0].Status != workflows.ApprovalExpired {
		t.Fatalf("expected expired/cancelled run, got run=%+v app=%+v", expRunAfter, expApps)
	}
}

func TestConcurrentApprovalDecisionRaceSafe(t *testing.T) {
	store := openApprovalTestDB(t)
	now := time.Now().UTC()
	engine := workflows.Engine{
		Store:     store,
		Approvals: store,
		Now:       func() time.Time { return now },
		Definitions: []workflows.Definition{{
			ID:      "race_gate",
			Trigger: workflows.Trigger{Manual: true},
			Steps:   []workflows.Step{{ID: "s1", Action: "approval", ApproverRoles: []string{"manager"}}},
		}},
	}
	ctx := context.Background()
	_, _, err := engine.StartRun(ctx, "race_gate", "manual", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = engine.RunOnce(ctx)
	apps, _ := store.ListApprovals(ctx, workflows.ListApprovalsFilter{Status: workflows.ApprovalPending})
	app := apps[0]

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		successes int
	)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			p := workflows.ApproverPrincipal{UserID: "mgr_" + string(rune('a'+idx)), Role: "manager"}
			if _, _, _, rec, err := engine.DecideApproval(ctx, app.ID, p, workflows.ApprovalDecisionApprove, "ok", app.Version, ""); err == nil && rec {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("expected exactly 1 concurrent winner, got %d", successes)
	}
}

type staticGoResolver struct {
	fn func(ctx context.Context, input map[string]any) (map[string]any, error)
}

func (r staticGoResolver) Resolve(name string) (func(ctx context.Context, input map[string]any) (map[string]any, error), bool) {
	return r.fn, true
}
