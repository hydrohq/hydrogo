package workflows_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/workflows"
)

func TestValidateGraphIssuesAndCycles(t *testing.T) {
	invalid := workflows.Definition{
		ID: "lead_chase",
		Trigger: workflows.Trigger{
			Event: "order.paid",
		},
		Steps: []workflows.Step{
			{ID: "check_vip", Action: "if_else", When: "", OnTrue: "missing_step"},
			{ID: "halt_low", Action: "filter", When: "", Next: "send_hi"},
			{ID: "send_hi", Action: "mail.send", To: "", Subject: "", Next: "send_hi"},
		},
	}

	if err := workflows.ValidateDraft(invalid); err != nil {
		t.Fatalf("ValidateDraft should allow incomplete action fields on WIP draft, got %v", err)
	}

	issues := workflows.ValidateGraph(invalid)
	if len(issues) < 6 {
		t.Fatalf("expected >= 6 validation issues, got %d: %+v", len(issues), issues)
	}

	codes := map[string]int{}
	for _, iss := range issues {
		codes[iss.Code]++
	}
	if codes["required"] < 3 || codes["unknown_target"] != 1 || codes["self_loop"] != 1 {
		t.Fatalf("unexpected validation issue distribution: %+v (%+v)", codes, issues)
	}

	// Cycle detection across 2 steps.
	cyclic := workflows.Definition{
		ID:      "cyclic_flow",
		Trigger: workflows.Trigger{Manual: true},
		Steps: []workflows.Step{
			{ID: "a", Action: "delay", Duration: "1m", Next: "b"},
			{ID: "b", Action: "delay", Duration: "1m", Next: "a"},
		},
	}
	cycleIssues := workflows.ValidateGraph(cyclic)
	foundCycle := false
	for _, iss := range cycleIssues {
		if iss.Code == "cycle" {
			foundCycle = true
		}
	}
	if !foundCycle {
		t.Fatalf("expected cycle issue for a <-> b, got %+v", cycleIssues)
	}
}

func TestEngineBranchingIfElseAndFilter(t *testing.T) {
	store := openWorkflowTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	def := workflows.Definition{
		ID:      "deal_router",
		Name:    "Deal Router",
		Trigger: workflows.Trigger{Event: "order.paid", Manual: true},
		Steps: []workflows.Step{
			{
				ID:      "route_value",
				Action:  "if_else",
				When:    "event.amount >= 500",
				OnTrue:  "filter_vip",
				OnFalse: "notify_standard",
			},
			{
				ID:     "filter_vip",
				Action: "filter",
				When:   "event.tier == \"vip\"",
				Next:   "notify_vip",
			},
			{
				ID:      "notify_vip",
				Action:  "mail.send",
				To:      "{{event.email}}",
				Subject: "VIP {{event.amount}}",
				Text:    "VIP route",
				Next:    workflows.TerminalEdge,
			},
			{
				ID:      "notify_standard",
				Action:  "mail.send",
				To:      "{{event.email}}",
				Subject: "Std {{event.amount}}",
				Text:    "Standard route",
			},
		},
	}

	mailer := &fakeMailer{}
	engine := workflows.Engine{
		Definitions: []workflows.Definition{def},
		Store:       store,
		Actions:     workflows.ActionExecutor{Mailer: mailer},
		Now:         func() time.Time { return now },
	}

	// Case 1: amount=800, tier=vip -> OnTrue -> filter_vip passes -> notify_vip (does NOT fall through to notify_standard).
	r1, _, err := engine.StartRun(ctx, "deal_router", "manual", "", map[string]any{"amount": 800, "tier": "vip", "email": "vip@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	gotR1, _ := store.GetRun(ctx, r1.ID)
	if gotR1.Status != workflows.StatusCompleted {
		t.Fatalf("r1 status = %s (%s)", gotR1.Status, gotR1.LastError)
	}
	if len(mailer.sent) != 1 || !strings.Contains(mailer.sent[0], "VIP 800") {
		t.Fatalf("expected only VIP email, got %+v", mailer.sent)
	}

	// Case 2: amount=800, tier=free -> OnTrue -> filter_vip halts cleanly without running notify_vip.
	r2, _, err := engine.StartRun(ctx, "deal_router", "manual", "", map[string]any{"amount": 800, "tier": "free", "email": "free@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	gotR2, _ := store.GetRun(ctx, r2.ID)
	if gotR2.Status != workflows.StatusCompleted {
		t.Fatalf("r2 should finish completed on halted filter, got %s (%s)", gotR2.Status, gotR2.LastError)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("halted filter must not send any email, got %+v", mailer.sent)
	}
	stepsR2, _ := store.ListSteps(ctx, r2.ID)
	if len(stepsR2) != 2 || stepsR2[1].StepID != "filter_vip" || stepsR2[1].Status != workflows.StatusSkipped {
		t.Fatalf("unexpected steps on halted filter: %+v", stepsR2)
	}

	// Case 3: amount=100 -> OnFalse -> notify_standard.
	r3, _, err := engine.StartRun(ctx, "deal_router", "manual", "", map[string]any{"amount": 100, "tier": "vip", "email": "std@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	gotR3, _ := store.GetRun(ctx, r3.ID)
	if gotR3.Status != workflows.StatusCompleted {
		t.Fatalf("r3 status = %s (%s)", gotR3.Status, gotR3.LastError)
	}
	if len(mailer.sent) != 2 || !strings.Contains(mailer.sent[1], "Std 100") {
		t.Fatalf("expected Standard email, got %+v", mailer.sent)
	}
}

func TestEngineDAGApprovalResumesToWiredTargetAndDraftTestRun(t *testing.T) {
	store := openWorkflowTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)

	draftDef := workflows.Definition{
		ID:      "dag_approval_draft",
		Name:    "DAG Approval Draft",
		Trigger: workflows.Trigger{Manual: true},
		Steps: []workflows.Step{
			{
				ID:            "gate",
				Action:        "approval",
				ApproverRoles: []string{"admin"},
				TitleTemplate: "Approve {{event.code}}",
				Next:          "final_note",
			},
			{
				ID:      "unrelated_branch",
				Action:  "mail.send",
				To:      "wrong@example.com",
				Subject: "Wrong",
			},
			{
				ID:      "final_note",
				Action:  "mail.send",
				To:      "ok@example.com",
				Subject: "Approved {{event.code}}",
			},
		},
	}

	mailer := &fakeMailer{}
	engine := workflows.Engine{
		DefinitionStore: store,
		Store:           store,
		Approvals:       store,
		Actions:         workflows.ActionExecutor{Mailer: mailer},
		Now:             func() time.Time { return now },
	}

	run, err := engine.StartDraftRun(ctx, draftDef, map[string]any{"code": "D-42"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	approvals, err := store.ListApprovals(ctx, workflows.ListApprovalsFilter{RunID: run.ID})
	if err != nil || len(approvals) != 1 {
		t.Fatalf("expected 1 approval, got len=%d err=%v", len(approvals), err)
	}

	principal := workflows.ApproverPrincipal{UserID: "usr_admin", Role: "admin", IsAdmin: true}
	if _, _, _, _, err := engine.DecideApproval(ctx, approvals[0].ID, principal, workflows.ApprovalDecisionApprove, "ok", 1, "k1"); err != nil {
		t.Fatal(err)
	}

	if _, err := engine.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	gotRun, _ := store.GetRun(ctx, run.ID)
	if gotRun.Status != workflows.StatusCompleted {
		t.Fatalf("expected completed run after approval resume, got %s (%s)", gotRun.Status, gotRun.LastError)
	}
	var decodedState map[string]any
	_ = json.Unmarshal([]byte(gotRun.StateJSON), &decodedState)
	if len(mailer.sent) != 1 || !strings.Contains(mailer.sent[0], "ok@example.com|Approved D-42") {
		t.Fatalf("approval should jump straight to final_note skipping unrelated_branch, sent=%+v", mailer.sent)
	}

	// Ensure YAML invalid definition returns ValidationError cleanly.
	err = workflows.ValidateDefinition(workflows.Definition{ID: "bad", Trigger: workflows.Trigger{Manual: true}})
	var valErr *workflows.ValidationError
	if !errors.As(err, &valErr) || len(valErr.Issues) == 0 {
		t.Fatalf("expected *ValidationError, got %v", err)
	}
}
