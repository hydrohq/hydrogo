package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

func TestWorkflowDefinitionsVisualDAGLifecycleHTTP(t *testing.T) {
	yamlWF := map[string]string{
		"static_yaml.yaml": `id: static_yaml
name: Static YAML Flow
trigger:
  manual: true
steps:
  - id: wait_a_bit
    action: delay
    duration: 5m
`,
	}
	app, ts := newWorkflowTestServer(t, nil, []string{"core", "auth", "collections", "workflows"}, yamlWF)
	viewerUser, err := app.authSvc.CreateUser(context.Background(), "wf-dag-viewer@example.com", "Amber-River7!Cedar", auth.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	adminUser, err := app.authSvc.CreateUser(context.Background(), "wf-dag-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	viewerTok, _, err := app.authSvc.CreateSession(context.Background(), viewerUser.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminTok, _, err := app.authSvc.CreateSession(context.Background(), adminUser.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	client := ts.Client()

	// Viewer cannot create workflow definitions.
	vResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows", viewerTok, `{"id":"viewer_denied"}`)
	if vResp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer POST /workflows status = %d, want 403", vResp.StatusCode)
	}
	_ = vResp.Body.Close()

	// 1. Create a draft workflow.
	createResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows", adminTok, `{
		"id": "lead_followup_ui",
		"name": "Chase quiet leads",
		"description": "VIP deals alert sales immediately",
		"trigger": {"manual": true},
		"steps": [
			{"id": "check_val", "label": "Value > 500", "action": "if_else", "when": "event.value >= 500", "on_true": "create_task", "on_false": "", "ui": {"x": 120, "y": 40}},
			{"id": "create_task", "label": "Create CRM Note", "action": "record.create", "collection": "", "data": {"title": "Call {{event.company}}"}, "ui": {"x": 420, "y": 20}}
		]
	}`)
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /workflows status = %d", createResp.StatusCode)
	}
	var createdEnv struct {
		Data workflowDetailDTO `json:"data"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&createdEnv); err != nil {
		t.Fatal(err)
	}
	_ = createResp.Body.Close()
	if len(createdEnv.Data.Issues) == 0 || createdEnv.Data.Issues[0].StepID != "create_task" {
		t.Fatalf("expected live validation issue on create_task missing collection, got %+v", createdEnv.Data.Issues)
	}

	// 2. Enable before publish -> 409 Conflict; Publish invalid draft -> 422.
	enBefore := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/lead_followup_ui/toggle", adminTok, `{"enabled": true}`)
	if enBefore.StatusCode != http.StatusConflict {
		t.Fatalf("toggle before publish status = %d, want 409", enBefore.StatusCode)
	}
	_ = enBefore.Body.Close()

	pubInvalid := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/lead_followup_ui/publish", adminTok, `{"expected_version": 1}`)
	if pubInvalid.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("publish invalid draft status = %d, want 422", pubInvalid.StatusCode)
	}
	_ = pubInvalid.Body.Close()

	// 3. Fix missing collection in draft -> 0 issues.
	updResp := doStaffRequest(t, client, http.MethodPut, ts.URL+"/api/v1/admin/workflows/lead_followup_ui", adminTok, `{
		"expected_version": 1,
		"draft": {
			"id": "lead_followup_ui",
			"name": "Chase quiet leads",
			"trigger": {"manual": true},
			"steps": [
				{"id": "check_val", "label": "Value > 500", "action": "if_else", "when": "event.value >= 500", "on_true": "create_task", "on_false": "__end__", "ui": {"x": 120, "y": 40}},
				{"id": "create_task", "label": "Create CRM Note", "action": "record.create", "collection": "wf_notes", "data": {"title": "Call {{event.company}}"}, "ui": {"x": 420, "y": 20}}
			]
		}
	}`)
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT draft status = %d", updResp.StatusCode)
	}
	var updEnv struct {
		Data workflowDetailDTO `json:"data"`
	}
	if err := json.NewDecoder(updResp.Body).Decode(&updEnv); err != nil {
		t.Fatal(err)
	}
	_ = updResp.Body.Close()
	if len(updEnv.Data.Issues) != 0 || updEnv.Data.Workflow.DraftVersion != 2 {
		t.Fatalf("expected 0 issues and draft_version=2, got issues=%+v ver=%d", updEnv.Data.Issues, updEnv.Data.Workflow.DraftVersion)
	}

	// 4. Test-run the unpublished draft (`use_draft: true`), execute RunOnce, verify record creation.
	testRunResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/lead_followup_ui/trigger", adminTok, `{"use_draft": true, "payload": {"value": 900, "company": "Acme"}}`)
	if testRunResp.StatusCode != http.StatusCreated {
		t.Fatalf("draft test run status = %d", testRunResp.StatusCode)
	}
	var runEnv struct {
		Data struct {
			Run workflows.Run `json:"run"`
		} `json:"data"`
	}
	if err := json.NewDecoder(testRunResp.Body).Decode(&runEnv); err != nil {
		t.Fatal(err)
	}
	_ = testRunResp.Body.Close()
	if processed, err := app.workflowEngine.RunOnce(t.Context()); err != nil || !processed {
		t.Fatalf("RunOnce draft failed: processed=%v err=%v", processed, err)
	}
	notes, err := app.collectionService.ListRecords(t.Context(), "wf_notes", 10, 0)
	if err != nil || len(notes) != 1 || notes[0].Data["title"] != "Call Acme" {
		t.Fatalf("expected wf_notes record from draft DAG run, got len=%d err=%v notes=%+v", len(notes), err, notes)
	}

	// 5. Publish v1, inspect YAML export + merged list, toggle off/on.
	pubResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/lead_followup_ui/publish", adminTok, `{"expected_version": 2}`)
	if pubResp.StatusCode != http.StatusOK {
		t.Fatalf("publish valid draft status = %d", pubResp.StatusCode)
	}
	var pubEnv struct {
		Data workflowDetailDTO `json:"data"`
	}
	if err := json.NewDecoder(pubResp.Body).Decode(&pubEnv); err != nil {
		t.Fatal(err)
	}
	_ = pubResp.Body.Close()
	if !pubEnv.Data.Workflow.Enabled || pubEnv.Data.Workflow.PublishedVersion != 1 || !strings.Contains(pubEnv.Data.YAML, "on_true: create_task") {
		t.Fatalf("unexpected publish response: %+v", pubEnv.Data)
	}

	// List should show both YAML (read_only) and DB workflow.
	listResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/workflows", adminTok, "")
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /workflows status = %d", listResp.StatusCode)
	}
	var listEnv struct {
		Data struct {
			Workflows []workflowSummaryDTO `json:"workflows"`
		} `json:"data"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listEnv); err != nil {
		t.Fatal(err)
	}
	_ = listResp.Body.Close()
	if len(listEnv.Data.Workflows) != 2 {
		t.Fatalf("expected 2 merged workflows, got %d", len(listEnv.Data.Workflows))
	}

	// Restore version 1 works & mutating YAML definition returns 409 Conflict.
	restResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/lead_followup_ui/versions/1/restore", adminTok, `{}`)
	if restResp.StatusCode != http.StatusOK {
		t.Fatalf("restore v1 status = %d", restResp.StatusCode)
	}
	_ = restResp.Body.Close()

	yamlEditResp := doStaffRequest(t, client, http.MethodPut, ts.URL+"/api/v1/admin/workflows/static_yaml", adminTok, `{"id": "static_yaml"}`)
	if yamlEditResp.StatusCode != http.StatusConflict {
		t.Fatalf("mutating read-only YAML workflow expected 409, got %d", yamlEditResp.StatusCode)
	}
	_ = yamlEditResp.Body.Close()

	// Disable and verify live trigger is blocked with 409.
	togOff := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/lead_followup_ui/toggle", adminTok, `{"enabled": false}`)
	if togOff.StatusCode != http.StatusOK {
		t.Fatalf("toggle false status = %d", togOff.StatusCode)
	}
	_ = togOff.Body.Close()
	trigDisabled := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/lead_followup_ui/trigger", adminTok, `{}`)
	if trigDisabled.StatusCode != http.StatusConflict {
		t.Fatalf("trigger disabled workflow expected 409, got %d", trigDisabled.StatusCode)
	}
	_ = trigDisabled.Body.Close()
}
