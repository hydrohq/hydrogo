package workflows_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/workflows"
	workflowstore "github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
	"github.com/hydrohq/hydrogo/migrations"
)

type fakeMailer struct {
	sent []string
}

func (m *fakeMailer) Send(_ context.Context, to, subject, text string) error {
	m.sent = append(m.sent, to+"|"+subject+"|"+text)
	return nil
}

type fakeRecords struct {
	created []string
	updated []string
}

func (r *fakeRecords) Create(_ context.Context, col string, data map[string]any) (string, error) {
	r.created = append(r.created, col)
	return "rec_created_1", nil
}

func (r *fakeRecords) Update(_ context.Context, col, id string, data map[string]any) error {
	r.updated = append(r.updated, col+":"+id)
	return nil
}

type mapGoActions map[string]func(ctx context.Context, input map[string]any) (map[string]any, error)

func (m mapGoActions) Resolve(name string) (func(ctx context.Context, input map[string]any) (map[string]any, error), bool) {
	fn, ok := m[name]
	return fn, ok
}

func openWorkflowTestStore(t *testing.T) workflowstore.Store {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "workflows.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return workflowstore.Store{DB: db, Dialect: database.SQLite}
}

func TestEngineCrashRestartDurabilityAndActions(t *testing.T) {
	store := openWorkflowTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	mailer := &fakeMailer{}
	records := &fakeRecords{}
	var step1Calls, step4Calls atomic.Int32
	var receivedFromStep1 any

	actions := mapGoActions{
		"step_one": func(_ context.Context, in map[string]any) (map[string]any, error) {
			step1Calls.Add(1)
			return map[string]any{"token": "tok-" + in["email"].(string)}, nil
		},
		"step_four": func(_ context.Context, in map[string]any) (map[string]any, error) {
			step4Calls.Add(1)
			receivedFromStep1 = in["prev_token"]
			return map[string]any{"done": true}, nil
		},
	}

	defs := []workflows.Definition{
		{
			ID:      "onboarding",
			Trigger: workflows.Trigger{Event: "member.registered"},
			Steps: []workflows.Step{
				{ID: "prepare", Action: "go.handler", Handler: "step_one", Input: map[string]any{"email": "{{ event.email }}"}},
				{ID: "send_mail", Action: "mail.send", To: "{{ event.email }}", Subject: "Hi", Text: "Token={{ steps.prepare.token }}"},
				{ID: "wait_step", Action: "delay", Duration: "2h"},
				{ID: "create_rec", Action: "record.create", Collection: "audit_notes", Data: map[string]any{"email": "{{ event.email }}"}},
				{ID: "update_rec", Action: "record.update", Collection: "audit_notes", RecordID: "{{ steps.create_rec.id }}", Data: map[string]any{"status": "done"}},
				{ID: "finalize", Action: "go.handler", Handler: "step_four", Input: map[string]any{"prev_token": "{{ steps.prepare.token }}"}},
			},
		},
	}

	engine1 := workflows.Engine{
		Definitions: defs,
		Store:       store,
		Actions:     workflows.ActionExecutor{Mailer: mailer, Records: records, GoActions: actions},
		Now:         func() time.Time { return now },
		WorkerID:    "worker-before-crash",
	}

	// Idempotent event trigger starts only 1 run.
	started, err := engine1.TriggerEvent(ctx, "member.registered", "evt-1", map[string]any{"email": "ada@example.com"})
	if err != nil || started != 1 {
		t.Fatalf("first TriggerEvent started=%d err=%v", started, err)
	}
	startedAgain, err := engine1.TriggerEvent(ctx, "member.registered", "evt-1", map[string]any{"email": "ada@example.com"})
	if err != nil || startedAgain != 0 {
		t.Fatalf("duplicate TriggerEvent started=%d err=%v", startedAgain, err)
	}

	// Execute until delay suspends run into StatusWaiting.
	worked, err := engine1.RunOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("engine1.RunOnce worked=%v err=%v", worked, err)
	}
	runs, err := store.ListRuns(ctx, workflows.ListRunsFilter{WorkflowID: "onboarding"})
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%+v err=%v", runs, err)
	}
	if runs[0].Status != workflows.StatusWaiting || runs[0].CurrentStepIndex != 3 {
		t.Fatalf("expected waiting at step 3, got status=%s idx=%d", runs[0].Status, runs[0].CurrentStepIndex)
	}
	if len(mailer.sent) != 1 || mailer.sent[0] != "ada@example.com|Hi|Token=tok-ada@example.com" {
		t.Fatalf("unexpected mailer output: %v", mailer.sent)
	}

	// Simulate server restart with a brand new Engine instance before delay expires.
	engine2 := workflows.Engine{
		Definitions: defs,
		Store:       store,
		Actions:     workflows.ActionExecutor{Mailer: mailer, Records: records, GoActions: actions},
		Now:         func() time.Time { return now.Add(time.Hour) },
		WorkerID:    "worker-after-restart",
	}
	worked, err = engine2.RunOnce(ctx)
	if err != nil || worked {
		t.Fatalf("expected no due work before delay expires, got worked=%v err=%v", worked, err)
	}

	// Advance clock past 2h delay and resume from persisted state.
	engine2.Now = func() time.Time { return now.Add(2*time.Hour + time.Second) }
	worked, err = engine2.RunOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("engine2.RunOnce after delay worked=%v err=%v", worked, err)
	}

	finalRun, err := store.GetRun(ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if finalRun.Status != workflows.StatusCompleted || receivedFromStep1 != "tok-ada@example.com" {
		t.Fatalf("finalRun=%+v receivedFromStep1=%v", finalRun, receivedFromStep1)
	}
	if step1Calls.Load() != 1 || step4Calls.Load() != 1 || len(records.created) != 1 || len(records.updated) != 1 {
		t.Fatalf("unexpected step execution counts: s1=%d s4=%d created=%v updated=%v", step1Calls.Load(), step4Calls.Load(), records.created, records.updated)
	}

	steps, err := store.ListSteps(ctx, finalRun.ID)
	if err != nil || len(steps) != 6 {
		t.Fatalf("steps len=%d err=%v", len(steps), err)
	}
}

func TestEngineRetryPanicRecoveryAndReplay(t *testing.T) {
	store := openWorkflowTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	var step1Runs, step2Runs atomic.Int32
	var shouldFail atomic.Bool
	shouldFail.Store(true)

	actions := mapGoActions{
		"step1": func(context.Context, map[string]any) (map[string]any, error) {
			step1Runs.Add(1)
			return map[string]any{"v": 1}, nil
		},
		"flaky": func(context.Context, map[string]any) (map[string]any, error) {
			n := step2Runs.Add(1)
			if n == 1 {
				panic("transient panic")
			}
			if shouldFail.Load() {
				return nil, errors.New("temporary outage")
			}
			return map[string]any{"recovered": true}, nil
		},
	}

	defs := []workflows.Definition{
		{
			ID:      "retry_flow",
			Trigger: workflows.Trigger{Manual: true},
			Steps: []workflows.Step{
				{ID: "first", Action: "go.handler", Handler: "step1"},
				{ID: "second", Action: "go.handler", Handler: "flaky", Retry: workflows.RetryPolicy{MaxAttempts: 2, Backoff: "1m"}},
			},
		},
	}

	var failNotifs atomic.Int32
	var lastFailStep string
	engine := workflows.Engine{
		Definitions: defs,
		Store:       store,
		Actions:     workflows.ActionExecutor{GoActions: actions},
		Now:         func() time.Time { return now },
		OnRunFailed: func(_ context.Context, _ workflows.Run, stepID, _ string) {
			failNotifs.Add(1)
			lastFailStep = stepID
		},
	}

	run, created, err := engine.StartRun(ctx, "retry_flow", "manual", "", nil)
	if err != nil || !created {
		t.Fatalf("StartRun created=%v err=%v", created, err)
	}

	// Attempt 1 panics -> recovered -> status waiting for retry in 1m.
	if worked, err := engine.RunOnce(ctx); err != nil || !worked {
		t.Fatalf("attempt 1 worked=%v err=%v", worked, err)
	}
	mid, err := store.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mid.Status != workflows.StatusWaiting || mid.Attempts != 1 || mid.CurrentStepIndex != 1 {
		t.Fatalf("unexpected state after attempt 1: %+v", mid)
	}

	// Attempt 2 fails -> max_attempts=2 exhausted -> status failed.
	now = now.Add(2 * time.Minute)
	if worked, err := engine.RunOnce(ctx); err != nil || !worked {
		t.Fatalf("attempt 2 worked=%v err=%v", worked, err)
	}
	failedRun, err := store.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failedRun.Status != workflows.StatusFailed || failedRun.LastError != "temporary outage" {
		t.Fatalf("unexpected failed state: %+v", failedRun)
	}
	if failNotifs.Load() != 1 || lastFailStep != "second" {
		t.Fatalf("expected OnRunFailed once on second, got count=%d step=%q", failNotifs.Load(), lastFailStep)
	}

	// Fix transient issue and replay: step 1 must NOT run again!
	shouldFail.Store(false)
	replayed, err := engine.ReplayRun(ctx, run.ID)
	if err != nil || replayed.Status != workflows.StatusPending || replayed.CurrentStepIndex != 1 {
		t.Fatalf("ReplayRun = %+v err=%v", replayed, err)
	}
	if worked, err := engine.RunOnce(ctx); err != nil || !worked {
		t.Fatalf("replay RunOnce worked=%v err=%v", worked, err)
	}
	doneRun, err := store.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if doneRun.Status != workflows.StatusCompleted || step1Runs.Load() != 1 || step2Runs.Load() != 3 {
		t.Fatalf("doneRun=%+v step1Runs=%d step2Runs=%d", doneRun, step1Runs.Load(), step2Runs.Load())
	}
}

func TestEngineWhenConditionSkipsAndAdvances(t *testing.T) {
	ctx := context.Background()
	store := openWorkflowTestStore(t)
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	var vipCalls, fallbackCalls atomic.Int32
	actions := mapGoActions{
		"vip": func(_ context.Context, _ map[string]any) (map[string]any, error) {
			vipCalls.Add(1)
			return map[string]any{"tier": "vip"}, nil
		},
		"standard": func(_ context.Context, _ map[string]any) (map[string]any, error) {
			fallbackCalls.Add(1)
			return map[string]any{"tier": "standard"}, nil
		},
	}

	def := workflows.Definition{
		ID:      "tier_router",
		Trigger: workflows.Trigger{Manual: true},
		Steps: []workflows.Step{
			{ID: "vip_bonus", Action: "go.handler", Handler: "vip", When: "event.total_cents >= 50000"},
			{ID: "standard_path", Action: "go.handler", Handler: "standard", When: "steps.vip_bonus.skipped == true"},
		},
	}

	engine := workflows.Engine{
		Definitions: []workflows.Definition{def},
		Store:       store,
		Actions:     workflows.ActionExecutor{GoActions: actions},
		Now:         func() time.Time { return now },
	}

	// Low total skips VIP step and executes standard_path.
	lowRun, _, err := engine.StartRun(ctx, "tier_router", "manual", "", map[string]any{"total_cents": 20000})
	if err != nil {
		t.Fatal(err)
	}
	if worked, err := engine.RunOnce(ctx); err != nil || !worked {
		t.Fatalf("lowRun worked=%v err=%v", worked, err)
	}
	if vipCalls.Load() != 0 || fallbackCalls.Load() != 1 {
		t.Fatalf("lowRun calls vip=%d fallback=%d", vipCalls.Load(), fallbackCalls.Load())
	}
	lowSteps, err := store.ListSteps(ctx, lowRun.ID)
	if err != nil || len(lowSteps) != 2 {
		t.Fatalf("lowSteps=%+v err=%v", lowSteps, err)
	}
	if lowSteps[0].Status != workflows.StatusSkipped || lowSteps[1].Status != workflows.StatusCompleted {
		t.Fatalf("unexpected lowSteps statuses: %+v", lowSteps)
	}

	// High total runs VIP step and skips standard_path.
	highRun, _, err := engine.StartRun(ctx, "tier_router", "manual", "", map[string]any{"total_cents": 80000})
	if err != nil {
		t.Fatal(err)
	}
	if worked, err := engine.RunOnce(ctx); err != nil || !worked {
		t.Fatalf("highRun worked=%v err=%v", worked, err)
	}
	if vipCalls.Load() != 1 || fallbackCalls.Load() != 1 {
		t.Fatalf("highRun calls vip=%d fallback=%d", vipCalls.Load(), fallbackCalls.Load())
	}
	highSteps, err := store.ListSteps(ctx, highRun.ID)
	if err != nil || len(highSteps) != 2 {
		t.Fatalf("highSteps=%+v err=%v", highSteps, err)
	}
	if highSteps[0].Status != workflows.StatusCompleted || highSteps[1].Status != workflows.StatusSkipped {
		t.Fatalf("unexpected highSteps statuses: %+v", highSteps)
	}
}
