package hydrotest_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/hydrotest"
)

func TestMemoryRecordStoreAndWorkflowSpy(t *testing.T) {
	h := hydrotest.New(t)

	seeded := h.Records.Seed("orders", "ord_1", map[string]any{"total": 5000})
	if seeded.ID != "ord_1" || seeded.Data["total"] != 5000 {
		t.Fatalf("unexpected seeded record: %+v", seeded)
	}

	created, err := h.Runtime.Records().Create(context.Background(), "orders", map[string]any{"total": 9900})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Runtime.Records().Update(context.Background(), "orders", created.ID, map[string]any{"paid": true}); err != nil {
		t.Fatal(err)
	}
	got, err := h.Runtime.Records().Get(context.Background(), "orders", created.ID)
	if err != nil || got.Data["paid"] != true || got.Version != 2 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	h.Records.AssertCount(t, "orders", 2)

	if err := h.Runtime.Records().Delete(context.Background(), "orders", "ord_1"); err != nil {
		t.Fatal(err)
	}
	h.Records.AssertCount(t, "orders", 1)

	h.Workflows.FailNext(errors.New("queue paused"))
	if _, err := h.Runtime.TriggerWorkflow(context.Background(), "welcome", nil); err == nil {
		t.Fatal("expected injected FailNext error")
	}
	runID, err := h.Runtime.TriggerWorkflow(context.Background(), "welcome", map[string]any{"email": "ada@example.com"})
	if err != nil || runID == "" {
		t.Fatalf("runID=%q err=%v", runID, err)
	}
	call := h.Workflows.AssertTriggered(t, "welcome")
	if call.Payload["email"] != "ada@example.com" {
		t.Fatalf("unexpected captured payload: %+v", call)
	}
}

func TestHarnessRoutesHooksCronAndWorkflowActions(t *testing.T) {
	h := hydrotest.New(t)
	h.MustRegister(t, func(app *hydrogo.App) error {
		app.OnBeforeMemberRegister(func(_ context.Context, e *hydrogo.MemberRegisterEvent) error {
			if !strings.HasSuffix(e.Email, "@acme.test") {
				return hydrogo.Forbidden("invite required")
			}
			return nil
		})
		app.OnBeforeRecordCreate("orders", func(_ context.Context, e *hydrogo.RecordEvent) error {
			e.Data["tagged"] = true
			return nil
		})
		app.OnAfterOrderPaid(func(ctx context.Context, e *hydrogo.OrderEvent) {
			_, _ = h.Runtime.TriggerWorkflow(ctx, "order-receipt", map[string]any{"order_id": e.OrderID})
		})
		if err := app.Route("POST /api/v1/custom/orders/sync", hydrogo.RequireMember(), func(w http.ResponseWriter, r *http.Request) {
			member, _ := hydrogo.MemberFromContext(r.Context())
			rt, _ := hydrogo.RuntimeFromContext(r.Context())
			var body struct {
				OrderID string `json:"order_id"`
			}
			if !hydrogo.DecodeJSON(w, r, &body, 4096) {
				return
			}
			runID, err := rt.TriggerWorkflow(r.Context(), "erp-sync", map[string]any{
				"order_id": body.OrderID,
				"tenant":   hydrogo.TenantIDFromContext(r.Context()),
				"email":    member.Email,
			})
			if err != nil {
				hydrogo.WriteError(w, r, http.StatusInternalServerError, err.Error(), nil)
				return
			}
			hydrogo.WriteData(w, http.StatusCreated, map[string]string{"run_id": runID}, nil)
		}); err != nil {
			return err
		}
		if err := app.Route("GET /api/v1/admin/custom/stats", hydrogo.RequireStaff("ops"), func(w http.ResponseWriter, r *http.Request) {
			staff, _ := hydrogo.StaffFromContext(r.Context())
			hydrogo.WriteData(w, http.StatusOK, map[string]string{"role": staff.Role}, nil)
		}); err != nil {
			return err
		}
		if err := app.Cron("nightly", "0 3 * * *", func(ctx context.Context, rt *hydrogo.Runtime) error {
			_, err := rt.Records().Create(ctx, "audit_runs", map[string]any{"ok": true})
			return err
		}); err != nil {
			return err
		}
		return app.WorkflowAction("erp.handle", func(_ context.Context, _ *hydrogo.Runtime, in map[string]any) (map[string]any, error) {
			return map[string]any{"handled": in["id"]}, nil
		})
	})

	// Member route rejects anonymous calls with 401 and succeeds with AsMember.
	unauth := h.DoRoute(t, http.MethodPost, "/api/v1/custom/orders/sync", map[string]string{"order_id": "ord_1"})
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status = %d, want 401", unauth.Code)
	}
	authed := h.DoRoute(t, http.MethodPost, "/api/v1/custom/orders/sync", map[string]string{"order_id": "ord_1"},
		hydrotest.AsMember("mem_1", "ada@acme.test"),
		hydrotest.WithTenant("t_acme"),
	)
	if authed.Code != http.StatusCreated {
		t.Fatalf("authed status = %d: %s", authed.Code, authed.Body.String())
	}
	var routeBody struct {
		Data map[string]string `json:"data"`
	}
	if err := json.NewDecoder(authed.Body).Decode(&routeBody); err != nil || routeBody.Data["run_id"] == "" {
		t.Fatalf("unexpected route body: %+v err=%v", routeBody, err)
	}
	syncCall := h.Workflows.AssertTriggered(t, "erp-sync")
	if syncCall.Payload["tenant"] != "t_acme" || syncCall.Payload["email"] != "ada@acme.test" {
		t.Fatalf("unexpected triggered payload: %+v", syncCall)
	}

	// Staff route checks.
	if res := h.DoRoute(t, http.MethodGet, "/api/v1/admin/custom/stats", nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("staff unauth = %d, want 401", res.Code)
	}
	if res := h.DoRoute(t, http.MethodGet, "/api/v1/admin/custom/stats", nil, hydrotest.AsStaff("u1", "admin@acme.test", "admin")); res.Code != http.StatusOK {
		t.Fatalf("staff authed = %d", res.Code)
	}

	// Hook triggers.
	if err := h.TriggerBeforeMemberRegister("outsider@gmail.com"); err == nil {
		t.Fatal("expected blocked non-acme registration")
	}
	if err := h.TriggerBeforeMemberRegister("ada@acme.test"); err != nil {
		t.Fatalf("unexpected reject: %v", err)
	}
	ev, err := h.TriggerBeforeRecordCreate("orders", map[string]any{"total": 100})
	if err != nil || ev.Data["tagged"] != true {
		t.Fatalf("ev=%+v err=%v", ev, err)
	}
	h.TriggerAfterOrderPaid(&hydrogo.OrderEvent{OrderID: "ord_paid_1"})
	h.Workflows.AssertTriggered(t, "order-receipt")

	// Cron + workflow action.
	if err := h.RunCron(t, "nightly"); err != nil {
		t.Fatal(err)
	}
	h.Records.AssertCount(t, "audit_runs", 1)

	// Realtime spy captures Runtime.Publish calls.
	if err := h.Runtime.Publish(context.Background(), "public:alerts", map[string]any{"msg": "deployed"}); err != nil {
		t.Fatalf("Runtime.Publish: %v", err)
	}
	events := h.Realtime.Events()
	if len(events) != 1 || events[0].Channel != "public:alerts" {
		t.Fatalf("unexpected realtime spy events: %+v", events)
	}
	h.Realtime.Reset()
	if len(h.Realtime.Events()) != 0 {
		t.Fatal("expected empty events after Reset")
	}

	out, err := h.RunWorkflowAction(t, "erp.handle", map[string]any{"id": "42"})
	if err != nil || out["handled"] != "42" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestHarnessEdgeCasesAndIsolation(t *testing.T) {
	h := hydrotest.New(t)

	// Missing record errors + deep-clone isolation.
	if _, err := h.Records.Get(context.Background(), "notes", "missing"); !errors.Is(err, hydrotest.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound on Get, got %v", err)
	}
	if _, err := h.Records.Update(context.Background(), "notes", "missing", map[string]any{"a": 1}); !errors.Is(err, hydrotest.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound on Update, got %v", err)
	}
	if err := h.Records.Delete(context.Background(), "notes", "missing"); !errors.Is(err, hydrotest.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound on Delete, got %v", err)
	}

	rec := h.Records.Seed("notes", "n1", map[string]any{"title": "Original"})
	rec.Data["title"] = "MutatedOutside"
	if got := h.Records.All("notes"); len(got) != 1 || got[0].Data["title"] != "Original" {
		t.Fatalf("stored map mutated from caller copy: %+v", got)
	}

	// WorkflowSpy FailNext injects once then clears.
	boom := errors.New("queue unavailable")
	h.Workflows.FailNext(boom)
	if _, err := h.Runtime.TriggerWorkflow(context.Background(), "flow_x", nil); !errors.Is(err, boom) {
		t.Fatalf("expected injected boom, got %v", err)
	}
	if _, err := h.Runtime.TriggerWorkflow(context.Background(), "flow_x", map[string]any{"ok": true}); err != nil {
		t.Fatalf("expected FailNext cleared, got %v", err)
	}
	if calls := h.Workflows.Triggered(); len(calls) != 1 || calls[0].WorkflowID != "flow_x" {
		t.Fatalf("unexpected Triggered calls: %+v", calls)
	}

	// Public route, WithHeader, string body, and HTTP 400 error helper.
	h.MustRegister(t, func(app *hydrogo.App) error {
		return app.Route("POST /api/v1/custom/echo", hydrogo.PublicAccess(), func(w http.ResponseWriter, r *http.Request) {
			hdr := r.Header.Get("X-Trace")
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				hydrogo.WriteError(w, r, http.StatusBadRequest, "bad json", nil)
				return
			}
			hydrogo.WriteData(w, http.StatusOK, map[string]any{"trace": hdr, "body": body}, nil)
		})
	})

	badRes := h.DoRoute(t, http.MethodPost, "/api/v1/custom/echo", "{invalid")
	if badRes.Code != http.StatusBadRequest || !strings.Contains(badRes.Body.String(), "bad json") {
		t.Fatalf("bad json status=%d body=%s", badRes.Code, badRes.Body.String())
	}
	okRes := h.DoRoute(t, http.MethodPost, "/api/v1/custom/echo", []byte(`{"ping":true}`), hydrotest.WithHeader("X-Trace", "tr-9"))
	if okRes.Code != http.StatusOK || !strings.Contains(okRes.Body.String(), `"trace":"tr-9"`) {
		t.Fatalf("okRes status=%d body=%s", okRes.Code, okRes.Body.String())
	}

	// Record update and delete hooks.
	var deletedID string
	h.MustRegister(t, func(app *hydrogo.App) error {
		app.OnBeforeRecordUpdate("notes", func(_ context.Context, ev *hydrogo.RecordEvent) error {
			ev.Data["reviewed"] = true
			return nil
		})
		app.OnBeforeRecordDelete("notes", func(_ context.Context, ev *hydrogo.RecordEvent) error {
			deletedID = ev.ID
			return nil
		})
		return nil
	})
	updEv, err := h.TriggerBeforeRecordUpdate("notes", "n1", map[string]any{"title": "New"}, map[string]any{"title": "Original"})
	if err != nil || updEv.Data["reviewed"] != true {
		t.Fatalf("TriggerBeforeRecordUpdate ev=%+v err=%v", updEv, err)
	}
	if err := h.TriggerBeforeRecordDelete("notes", "n1", map[string]any{"title": "New"}); err != nil || deletedID != "n1" {
		t.Fatalf("TriggerBeforeRecordDelete deletedID=%q err=%v", deletedID, err)
	}
}

func TestHarnessApprovalTriggerAndPluginCallback(t *testing.T) {
	h := hydrotest.New(t)
	h.MustRegister(t, func(app *hydrogo.App) error {
		if err := app.Route("POST /api/v1/admin/custom/expenses/submit", hydrogo.RequireStaff("editor"), func(w http.ResponseWriter, r *http.Request) {
			rt, _ := hydrogo.RuntimeFromContext(r.Context())
			runID, err := rt.TriggerWorkflow(r.Context(), "expense_two_tier", map[string]any{
				"doc":    "EXP-77",
				"amount": "1500.00",
			})
			if err != nil {
				hydrogo.WriteError(w, r, http.StatusInternalServerError, err.Error(), nil)
				return
			}
			hydrogo.WriteData(w, http.StatusCreated, map[string]string{"run_id": runID}, nil)
		}); err != nil {
			return err
		}
		return app.WorkflowAction("expense.post_approved", func(ctx context.Context, rt *hydrogo.Runtime, in map[string]any) (map[string]any, error) {
			rec, err := rt.Records().Create(ctx, "ledger_entries", map[string]any{
				"doc":         in["doc"],
				"approved_by": in["approved_by"],
			})
			if err != nil {
				return nil, err
			}
			return map[string]any{"entry_id": rec.ID}, nil
		})
	})

	resp := h.DoRoute(t, http.MethodPost, "/api/v1/admin/custom/expenses/submit", nil, hydrotest.AsStaff("u1", "ed@example.com", "editor"))
	if resp.Code != http.StatusCreated {
		t.Fatalf("submit status=%d body=%s", resp.Code, resp.Body.String())
	}
	h.Workflows.AssertTriggered(t, "expense_two_tier")
	out, err := h.RunWorkflowAction(t, "expense.post_approved", map[string]any{"doc": "EXP-77", "approved_by": "mgr_1"})
	if err != nil || out["entry_id"] == "" {
		t.Fatalf("RunWorkflowAction out=%+v err=%v", out, err)
	}
	h.Records.AssertCount(t, "ledger_entries", 1)
}
