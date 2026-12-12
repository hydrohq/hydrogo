package hydrogo_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/api"
)

type testPlugin struct {
	name  string
	calls int
}

func (p *testPlugin) Name() string { return p.name }
func (p *testPlugin) Register(app *hydrogo.App) {
	p.calls++
	app.OnAfterOrderPaid(func(context.Context, *hydrogo.OrderEvent) {})
}

func TestAppPluginDeduplication(t *testing.T) {
	app := hydrogo.New()
	p := &testPlugin{name: "invite-only"}
	app.UsePlugin(p)
	app.UsePlugin(p)
	if p.calls != 1 {
		t.Fatalf("expected plugin Register once, got %d", p.calls)
	}
	if hydrogo.DefaultApp() == nil {
		t.Fatal("DefaultApp returned nil")
	}
	hydrogo.Register(nil) // no panic
}

func TestHTTPErrorPublicBoundary(t *testing.T) {
	cases := []struct {
		name     string
		err      *hydrogo.HTTPError
		status   int
		message  string
		fieldKey string
	}{
		{"bad request", hydrogo.BadRequest("bad input"), 400, "bad input", ""},
		{"unauthorized", hydrogo.Unauthorized("login needed"), 401, "login needed", ""},
		{"forbidden", hydrogo.Forbidden("invite required"), 403, "invite required", ""},
		{"not found", hydrogo.NotFound("missing"), 404, "missing", ""},
		{"conflict", hydrogo.Conflict("duplicate"), 409, "duplicate", ""},
		{"unprocessable", hydrogo.Unprocessable("invalid fields", map[string]string{"email": "taken"}), 422, "invalid fields", "email"},
		{"clamped 500", &hydrogo.HTTPError{Status: 500, Message: "clamped"}, 400, "clamped", ""},
		{"clamped 200", &hydrogo.HTTPError{Status: 200}, 400, "request rejected", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var pub api.PublicStatusError = tc.err
			if pub.HTTPStatus() != tc.status {
				t.Fatalf("status = %d, want %d", pub.HTTPStatus(), tc.status)
			}
			if pub.PublicMessage() != tc.message || tc.err.Error() != tc.message {
				t.Fatalf("message = %q, want %q", pub.PublicMessage(), tc.message)
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			if !api.WritePublicError(rec, req, tc.err) {
				t.Fatal("WritePublicError returned false for HTTPError")
			}
			if rec.Code != tc.status {
				t.Fatalf("HTTP status = %d, want %d", rec.Code, tc.status)
			}
			if tc.fieldKey != "" {
				fields := pub.ErrorFields()
				if fields[tc.fieldKey] != "taken" {
					t.Fatalf("fields = %v", fields)
				}
				fields[tc.fieldKey] = "mutated"
				if pub.ErrorFields()[tc.fieldKey] != "taken" {
					t.Fatal("ErrorFields did not clone map")
				}
			}
		})
	}
}

func TestMemberAndOrderHooks(t *testing.T) {
	app := hydrogo.New()
	var order []string
	wantErr := hydrogo.Forbidden("invite required")

	app.OnBeforeMemberRegister(func(_ context.Context, e *hydrogo.MemberRegisterEvent) error {
		order = append(order, "first:"+e.Email)
		if e.Email == "blocked@example.com" {
			return wantErr
		}
		return nil
	})
	app.OnBeforeMemberRegister(func(_ context.Context, e *hydrogo.MemberRegisterEvent) error {
		order = append(order, "second:"+e.Email)
		return nil
	})
	app.OnAfterMemberRegister(func(context.Context, *hydrogo.MemberRegisterEvent) {
		panic("boom")
	})
	var afterCalled bool
	app.OnAfterMemberRegister(func(_ context.Context, e *hydrogo.MemberRegisterEvent) {
		afterCalled = true
		order = append(order, "after:"+e.MemberID)
	})

	err := app.RunBeforeMemberRegister(context.Background(), &hydrogo.MemberRegisterEvent{Email: "blocked@example.com"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected wantErr, got %v", err)
	}
	if len(order) != 1 || order[0] != "first:blocked@example.com" {
		t.Fatalf("short-circuit order mismatch: %v", order)
	}

	order = nil
	if err := app.RunBeforeMemberRegister(context.Background(), &hydrogo.MemberRegisterEvent{Email: "ok@example.com"}); err != nil {
		t.Fatal(err)
	}
	app.RunAfterMemberRegister(context.Background(), &hydrogo.MemberRegisterEvent{
		Email:     "ok@example.com",
		MemberID:  "mem_1",
		CreatedAt: time.Now(),
	})
	if !afterCalled || len(order) != 3 {
		t.Fatalf("expected all hooks after panic recovery, order=%v", order)
	}

	var paidID string
	app.OnAfterOrderPaid(func(context.Context, *hydrogo.OrderEvent) { panic("safe") })
	app.OnAfterOrderPaid(func(_ context.Context, e *hydrogo.OrderEvent) { paidID = e.OrderID })
	app.RunAfterOrderPaid(context.Background(), &hydrogo.OrderEvent{OrderID: "ord_123", TotalCents: 1990})
	if paidID != "ord_123" {
		t.Fatalf("paidID = %q", paidID)
	}
}

func TestRecordHooksWildcardAndMutation(t *testing.T) {
	app := hydrogo.New()
	var events []string

	app.OnBeforeRecordCreate("*", func(_ context.Context, e *hydrogo.RecordEvent) error {
		events = append(events, "before-create-*:"+e.Collection)
		e.Data["tagged"] = true
		return nil
	})
	app.OnBeforeRecordCreate("orders", func(_ context.Context, e *hydrogo.RecordEvent) error {
		events = append(events, "before-create-orders")
		if e.Data["reject"] == true {
			return hydrogo.Unprocessable("invalid order", map[string]string{"total": "invalid"})
		}
		return nil
	})
	app.OnAfterRecordCreate("orders", func(_ context.Context, e *hydrogo.RecordEvent) {
		events = append(events, "after-create-orders:"+e.ID)
	})
	app.OnBeforeRecordUpdate("orders", func(_ context.Context, e *hydrogo.RecordEvent) error {
		e.Data["updated_by_hook"] = "yes"
		events = append(events, "before-update:"+e.ID)
		return nil
	})
	app.OnAfterRecordUpdate("*", func(_ context.Context, e *hydrogo.RecordEvent) {
		events = append(events, "after-update:"+e.Collection)
	})
	app.OnBeforeRecordDelete("orders", func(_ context.Context, e *hydrogo.RecordEvent) error {
		events = append(events, "before-delete:"+e.ID)
		return nil
	})
	app.OnAfterRecordDelete("orders", func(_ context.Context, e *hydrogo.RecordEvent) {
		events = append(events, "after-delete:"+e.ID)
	})

	createEv := &hydrogo.RecordEvent{Collection: "orders", Data: map[string]any{"amount": 10}}
	if err := app.RunBeforeRecordCreate(context.Background(), createEv); err != nil {
		t.Fatal(err)
	}
	if createEv.Data["tagged"] != true {
		t.Fatal("expected BeforeCreate hook to mutate Data")
	}
	if err := app.RunBeforeRecordCreate(context.Background(), &hydrogo.RecordEvent{Collection: "orders", Data: map[string]any{"reject": true}}); err == nil {
		t.Fatal("expected rejection")
	}
	app.RunAfterRecordCreate(context.Background(), &hydrogo.RecordEvent{Collection: "orders", ID: "rec_1"})
	if err := app.RunBeforeRecordUpdate(context.Background(), &hydrogo.RecordEvent{Collection: "orders", ID: "rec_1", Data: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	app.RunAfterRecordUpdate(context.Background(), &hydrogo.RecordEvent{Collection: "orders", ID: "rec_1"})
	if err := app.RunBeforeRecordDelete(context.Background(), &hydrogo.RecordEvent{Collection: "orders", ID: "rec_1"}); err != nil {
		t.Fatal(err)
	}
	app.RunAfterRecordDelete(context.Background(), &hydrogo.RecordEvent{Collection: "orders", ID: "rec_1"})

	// Non-matching collection should only run "*" hooks.
	otherEv := &hydrogo.RecordEvent{Collection: "faq", Data: map[string]any{}}
	if err := app.RunBeforeRecordCreate(context.Background(), otherEv); err != nil {
		t.Fatal(err)
	}
	if len(events) != 10 {
		t.Fatalf("unexpected events (%d): %v", len(events), events)
	}
}

func TestRoutesCronWorkflowAndContextHelpers(t *testing.T) {
	app := hydrogo.New()

	if err := app.Route("", hydrogo.PublicAccess(), func(http.ResponseWriter, *http.Request) {}); err == nil {
		t.Fatal("expected error for empty pattern")
	}
	if err := app.Route("GET /api/v1/custom/ping", hydrogo.PublicAccess(), nil); err == nil {
		t.Fatal("expected error for nil handler")
	}
	if err := app.Route("POST /api/v1/custom/webhook", hydrogo.PublicAccess(), func(w http.ResponseWriter, r *http.Request) {
		hydrogo.WriteData(w, http.StatusOK, map[string]string{"ok": "yes"}, nil)
	}, hydrogo.CSRFExempt()); err != nil {
		t.Fatal(err)
	}
	if err := app.Route("POST /api/v1/custom/webhook", hydrogo.RequireMember(), func(http.ResponseWriter, *http.Request) {}); err == nil {
		t.Fatal("expected duplicate route error")
	}
	if err := app.Route("GET /api/v1/admin/custom/stats", hydrogo.RequireStaff("content:read"), func(http.ResponseWriter, *http.Request) {}); err != nil {
		t.Fatal(err)
	}
	if routes := app.Routes(); len(routes) != 2 || !routes[0].CSRFExempt || routes[1].Access != hydrogo.AccessStaff || routes[1].Permission != "content:read" {
		t.Fatalf("unexpected routes: %+v", routes)
	}

	if err := app.Cron("bad", "invalid-cron", func(context.Context, *hydrogo.Runtime) error { return nil }); err == nil {
		t.Fatal("expected invalid cron error")
	}
	if err := app.Cron("", "* * * * *", func(context.Context, *hydrogo.Runtime) error { return nil }); err == nil {
		t.Fatal("expected empty cron name error")
	}
	if err := app.Cron("sync", "*/5 * * * *", func(context.Context, *hydrogo.Runtime) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := app.Cron("sync", "*/5 * * * *", func(context.Context, *hydrogo.Runtime) error { return nil }); err == nil {
		t.Fatal("expected duplicate cron error")
	}
	if len(app.CronJobs()) != 1 {
		t.Fatalf("expected 1 cron job")
	}

	if err := app.WorkflowAction("", func(context.Context, *hydrogo.Runtime, map[string]any) (map[string]any, error) {
		return nil, nil
	}); err == nil {
		t.Fatal("expected empty workflow action error")
	}
	if err := app.WorkflowAction("erp.sync", func(_ context.Context, _ *hydrogo.Runtime, in map[string]any) (map[string]any, error) {
		return map[string]any{"synced": in["id"]}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.WorkflowAction("erp.sync", func(context.Context, *hydrogo.Runtime, map[string]any) (map[string]any, error) {
		return nil, nil
	}); err == nil {
		t.Fatal("expected duplicate workflow action error")
	}
	action, ok := app.WorkflowActionByName("erp.sync")
	if !ok {
		t.Fatal("expected workflow action lookup to succeed")
	}
	out, err := action(context.Background(), nil, map[string]any{"id": "1"})
	if err != nil || out["synced"] != "1" {
		t.Fatalf("unexpected action result: %v, %v", out, err)
	}

	rt := hydrogo.NewRuntime(nil, nil, nil)
	ctx := hydrogo.WithRuntimeContext(context.Background(), rt)
	ctx = hydrogo.WithMemberContext(ctx, hydrogo.MemberPrincipal{ID: "m1", Email: "m@example.com"})
	ctx = hydrogo.WithStaffContext(ctx, hydrogo.StaffPrincipal{ID: "u1", Email: "u@example.com", Role: "admin"})
	ctx = hydrogo.WithTenantIDContext(ctx, "tenant-a")
	if got, ok := hydrogo.RuntimeFromContext(ctx); !ok || got != rt {
		t.Fatal("RuntimeFromContext failed")
	}
	if got, ok := hydrogo.MemberFromContext(ctx); !ok || got.ID != "m1" {
		t.Fatal("MemberFromContext failed")
	}
	if got, ok := hydrogo.StaffFromContext(ctx); !ok || got.Role != "admin" {
		t.Fatal("StaffFromContext failed")
	}
	if got := hydrogo.TenantIDFromContext(ctx); got != "tenant-a" {
		t.Fatalf("TenantIDFromContext = %q", got)
	}
	if rt.Logger() == nil || rt.DB() != nil || rt.Records() != nil {
		t.Fatal("unexpected runtime accessors")
	}
}

func TestAppConcurrentSafety(t *testing.T) {
	app := hydrogo.New()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			app.OnBeforeMemberRegister(func(context.Context, *hydrogo.MemberRegisterEvent) error { return nil })
			app.OnAfterRecordCreate("*", func(context.Context, *hydrogo.RecordEvent) {})
			_ = app.RunBeforeMemberRegister(context.Background(), &hydrogo.MemberRegisterEvent{Email: "a@example.com"})
			app.RunAfterRecordCreate(context.Background(), &hydrogo.RecordEvent{Collection: "posts", ID: "1"})
			_ = app.Routes()
			_ = app.CronJobs()
		}()
	}
	wg.Wait()
}

type stubWorkflowTriggerer struct {
	gotID      string
	gotPayload map[string]any
	runID      string
	err        error
}

func (s *stubWorkflowTriggerer) Trigger(_ context.Context, workflowID string, payload map[string]any) (string, error) {
	s.gotID = workflowID
	s.gotPayload = payload
	return s.runID, s.err
}

func TestRuntimeTriggerWorkflow(t *testing.T) {
	var nilRT *hydrogo.Runtime
	if _, err := nilRT.TriggerWorkflow(context.Background(), "welcome", nil); !errors.Is(err, hydrogo.ErrWorkflowsDisabled) {
		t.Fatalf("nil runtime error = %v, want ErrWorkflowsDisabled", err)
	}

	unwired := hydrogo.NewRuntime(nil, nil, nil)
	if _, err := unwired.TriggerWorkflow(context.Background(), "welcome", nil); !errors.Is(err, hydrogo.ErrWorkflowsDisabled) {
		t.Fatalf("unwired runtime error = %v, want ErrWorkflowsDisabled", err)
	}

	trig := &stubWorkflowTriggerer{runID: "wfr_123"}
	rt := hydrogo.NewRuntime(nil, nil, nil).WithWorkflows(trig)
	if _, err := rt.TriggerWorkflow(context.Background(), "   ", nil); err == nil {
		t.Fatal("expected error for empty workflowID")
	}

	runID, err := rt.TriggerWorkflow(context.Background(), " welcome ", nil)
	if err != nil {
		t.Fatalf("TriggerWorkflow unexpected error: %v", err)
	}
	if runID != "wfr_123" || trig.gotID != "welcome" || trig.gotPayload == nil {
		t.Fatalf("got runID=%q id=%q payload=%v", runID, trig.gotID, trig.gotPayload)
	}
}

type stubRealtimePublisher struct {
	ch      string
	payload any
	err     error
}

func (s *stubRealtimePublisher) Publish(_ context.Context, channel string, payload any) error {
	s.ch = channel
	s.payload = payload
	return s.err
}

func TestRuntimePublishAndNilSafety(t *testing.T) {
	var nilRT *hydrogo.Runtime
	if nilRT.DB() != nil || nilRT.Records() != nil || nilRT.Logger() == nil {
		t.Fatal("nil runtime accessors returned invalid values")
	}
	if err := nilRT.Publish(context.Background(), "public:news", nil); !errors.Is(err, hydrogo.ErrRealtimeDisabled) {
		t.Fatalf("nil runtime Publish err = %v, want ErrRealtimeDisabled", err)
	}
	if ctxRT, ok := hydrogo.RuntimeFromContext(nil); ok || ctxRT != nil {
		t.Fatal("expected nil ctx RuntimeFromContext to return false")
	}

	rt := hydrogo.NewRuntime(nil, nil, nil)
	if err := rt.Publish(context.Background(), "public:news", map[string]any{"x": 1}); !errors.Is(err, hydrogo.ErrRealtimeDisabled) {
		t.Fatalf("unwired Publish err = %v, want ErrRealtimeDisabled", err)
	}

	pub := &stubRealtimePublisher{}
	rt.WithRealtime(pub)
	if err := rt.Publish(context.Background(), "   ", nil); err == nil {
		t.Fatal("expected empty channel error")
	}
	if err := rt.Publish(context.Background(), " staff:alerts ", map[string]any{"ok": true}); err != nil {
		t.Fatalf("Publish unexpected error: %v", err)
	}
	if pub.ch != "staff:alerts" {
		t.Fatalf("got trimmed channel %q, want staff:alerts", pub.ch)
	}
}
