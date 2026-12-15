package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

func doStaffRequestWithHeaders(t *testing.T, client *http.Client, method, targetURL, sessionToken, body string, headers map[string]string) *http.Response {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req, err := http.NewRequest(method, targetURL, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: sessionToken})
	csrf := strings.Repeat("d", 64)
	req.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: csrf})
	req.Header.Set(security.CSRFHeaderName, csrf)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestWorkflowApprovalsHTTPFlowPermissionsIdempotencyAndBadge(t *testing.T) {
	ext := hydrogo.New()
	var finalized atomic.Int32
	if err := ext.WorkflowAction("expense.finalize", func(_ context.Context, _ *hydrogo.Runtime, in map[string]any) (map[string]any, error) {
		finalized.Add(1)
		return map[string]any{"finalized_by": in["approver"]}, nil
	}); err != nil {
		t.Fatal(err)
	}

	yamlDefs := map[string]string{
		"expense.yaml": `id: expense_signoff
name: Expense Signoff
trigger:
  manual: true
steps:
  - id: editor_gate
    action: approval
    approver_roles: ["editor"]
    title_template: "Review Expense {{ event.code }}"
    summary_fields: ["code", "amount"]
    timeout: 24h
    on_timeout: reject
  - id: admin_gate
    action: approval
    approver_roles: ["admin"]
    title_template: "Final Signoff {{ event.code }}"
  - id: finalize
    action: go.handler
    handler: expense.finalize
    input:
      approver: "{{ steps.admin_gate.decided_by }}"
`,
	}

	app, ts := newWorkflowTestServer(t, ext, []string{"auth", "collections", "workflows", "realtime"}, yamlDefs)
	client := ts.Client()

	viewer, err := app.authSvc.CreateUser(context.Background(), "app-viewer@example.com", "Amber-River7!Cedar", auth.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	editor, err := app.authSvc.CreateUser(context.Background(), "app-editor@example.com", "Amber-River7!Cedar", auth.RoleEditor)
	if err != nil {
		t.Fatal(err)
	}
	// Approval endpoints require PermissionOperations; the editor is an
	// operations-authorized approver via a per-user override.
	if err := app.userStore.ReplacePermissionOverrides(context.Background(), editor.ID, map[string]bool{auth.PermissionOperations: true}); err != nil {
		t.Fatal(err)
	}
	admin, err := app.authSvc.CreateUser(context.Background(), "app-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	viewerTok, _, _ := app.authSvc.CreateSession(context.Background(), viewer.ID, "ua", "127.0.0.1", time.Hour)
	editorTok, _, _ := app.authSvc.CreateSession(context.Background(), editor.ID, "ua", "127.0.0.1", time.Hour)
	adminTok, _, _ := app.authSvc.CreateSession(context.Background(), admin.ID, "ua", "127.0.0.1", time.Hour)

	sub, err := app.realtimeHub.SubscribeStream("", []string{"staff:approvals"})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	// Admin triggers workflow run #1 (approve flow).
	trigResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/expense_signoff/trigger", adminTok, `{"code":"EXP-1","amount":"420.00"}`)
	if trigResp.StatusCode != http.StatusCreated {
		t.Fatalf("trigger status = %d", trigResp.StatusCode)
	}
	trigResp.Body.Close()

	// Advance worker once -> creates editor_gate pending approval & emits realtime event.
	processed, err := app.workflowEngine.RunOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("RunOnce #1 processed=%v err=%v", processed, err)
	}
	select {
	case ev := <-sub.C:
		if ev.Topic != "staff:approvals" || !strings.Contains(string(ev.Data), "approval.requested") {
			t.Fatalf("unexpected realtime approval event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for approval.requested event")
	}

	// Viewer lacks PermissionOperations, so every approval endpoint is forbidden,
	// even without scope=all and regardless of approver selectors.
	vList := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/approvals?status=pending", viewerTok, "")
	vList.Body.Close()
	if vList.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer list status = %d, want 403", vList.StatusCode)
	}
	vScopeAll := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/approvals?scope=all", viewerTok, "")
	vScopeAll.Body.Close()
	if vScopeAll.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer scope=all status = %d, want 403", vScopeAll.StatusCode)
	}

	// Editor sidebar data shows approvals badge count == 1.
	eBadgeResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/sidebar-data", editorTok, "")
	if eBadgeResp.StatusCode != http.StatusOK {
		t.Fatalf("editor sidebar-data status = %d", eBadgeResp.StatusCode)
	}
	var badgeBody struct {
		Data hydrogo.AdminSidebarData `json:"data"`
	}
	_ = json.NewDecoder(eBadgeResp.Body).Decode(&badgeBody)
	eBadgeResp.Body.Close()
	if badgeBody.Data.Badges["approvals"].Count != 1 {
		t.Fatalf("editor approvals badge = %+v, want count=1", badgeBody.Data.Badges["approvals"])
	}

	// Editor lists pending approval.
	eList := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/approvals?status=pending", editorTok, "")
	var eBody struct {
		Data struct {
			Approvals []approvalItemPayload `json:"approvals"`
		} `json:"data"`
	}
	_ = json.NewDecoder(eList.Body).Decode(&eBody)
	eList.Body.Close()
	if len(eBody.Data.Approvals) != 1 || eBody.Data.Approvals[0].Title != "Review Expense EXP-1" {
		t.Fatalf("unexpected editor approvals list: %+v", eBody.Data.Approvals)
	}
	app1 := eBody.Data.Approvals[0]

	// Viewer cannot inspect or decide app1 directly (403).
	vGet := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/approvals/"+app1.ID, viewerTok, "")
	vGet.Body.Close()
	if vGet.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer direct GET status = %d, want 403", vGet.StatusCode)
	}
	vApprove := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/approvals/"+app1.ID+"/approve", viewerTok, `{"version":1}`, nil)
	vApprove.Body.Close()
	if vApprove.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer approve status = %d, want 403", vApprove.StatusCode)
	}

	// Stale version fails with 409 Conflict.
	staleResp := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/approvals/"+app1.ID+"/approve", editorTok, `{"version":99}`, map[string]string{"Idempotency-Key": "idem-stale"})
	staleResp.Body.Close()
	if staleResp.StatusCode != http.StatusConflict {
		t.Fatalf("stale version status = %d, want 409", staleResp.StatusCode)
	}

	// Editor approves with Idempotency-Key -> succeeds; replay succeeds cleanly; conflict key with reject fails 409.
	okResp := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/approvals/"+app1.ID+"/approve", editorTok, `{"version":1,"comment":"ok"}`, map[string]string{"Idempotency-Key": "idem-approve-1"})
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("editor approve status = %d, want 200", okResp.StatusCode)
	}
	replayResp := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/approvals/"+app1.ID+"/approve", editorTok, `{"version":1,"comment":"ok"}`, map[string]string{"Idempotency-Key": "idem-approve-1"})
	replayResp.Body.Close()
	if replayResp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent replay status = %d, want 200", replayResp.StatusCode)
	}
	conflictResp := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/approvals/"+app1.ID+"/reject", editorTok, `{"version":1,"comment":"oops"}`, map[string]string{"Idempotency-Key": "idem-approve-1"})
	conflictResp.Body.Close()
	if conflictResp.StatusCode != http.StatusConflict {
		t.Fatalf("idempotency conflict status = %d, want 409", conflictResp.StatusCode)
	}

	// Advance worker -> hits admin_gate -> admin approves -> finalize completes.
	_, _ = app.workflowEngine.RunOnce(context.Background())
	aList := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/approvals?status=pending", adminTok, "")
	var aBody struct {
		Data struct {
			Approvals []approvalItemPayload `json:"approvals"`
		} `json:"data"`
	}
	_ = json.NewDecoder(aList.Body).Decode(&aBody)
	aList.Body.Close()
	if len(aBody.Data.Approvals) != 1 || aBody.Data.Approvals[0].StepID != "admin_gate" {
		t.Fatalf("expected admin_gate pending, got %+v", aBody.Data.Approvals)
	}
	aApprove := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/approvals/"+aBody.Data.Approvals[0].ID+"/approve", adminTok, `{"version":1}`, nil)
	aApprove.Body.Close()
	if aApprove.StatusCode != http.StatusOK {
		t.Fatalf("admin approve status = %d", aApprove.StatusCode)
	}
	_, _ = app.workflowEngine.RunOnce(context.Background())
	if finalized.Load() != 1 {
		t.Fatalf("expected finalized handler call count 1, got %d", finalized.Load())
	}

	// Test rejection flow: empty comment -> 400 validation, with comment -> 200 & run cancelled.
	t2 := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/expense_signoff/trigger", adminTok, `{"code":"EXP-2","amount":"999.00"}`)
	t2.Body.Close()
	_, _ = app.workflowEngine.RunOnce(context.Background())
	eList2 := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/approvals?status=pending", editorTok, "")
	var eBody2 struct {
		Data struct {
			Approvals []approvalItemPayload `json:"approvals"`
		} `json:"data"`
	}
	_ = json.NewDecoder(eList2.Body).Decode(&eBody2)
	eList2.Body.Close()
	app2 := eBody2.Data.Approvals[0]

	emptyRej := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/approvals/"+app2.ID+"/reject", editorTok, `{"version":1}`, nil)
	emptyRej.Body.Close()
	if emptyRej.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reject without comment status = %d, want 422", emptyRej.StatusCode)
	}
	okRej := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/approvals/"+app2.ID+"/reject", editorTok, `{"version":1,"comment":"over budget"}`, nil)
	var rejPayload struct {
		Data struct {
			Approval approvalItemPayload `json:"approval"`
			Run      workflows.Run       `json:"run"`
		} `json:"data"`
	}
	_ = json.NewDecoder(okRej.Body).Decode(&rejPayload)
	okRej.Body.Close()
	if okRej.StatusCode != http.StatusOK || rejPayload.Data.Approval.Status != workflows.ApprovalRejected || rejPayload.Data.Run.Status != workflows.StatusCancelled {
		t.Fatalf("reject response status=%d data=%+v", okRej.StatusCode, rejPayload.Data)
	}

	// Ensure staff:approvals realtime channel authorizes staff.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=staff:approvals", nil)
	req = req.WithContext(auth.WithUser(req.Context(), editor))
	if _, _, ok := app.authorizeRealtimeRequest(rec, req); !ok {
		t.Fatal("staff editor should authorize staff:approvals realtime channel")
	}
}
