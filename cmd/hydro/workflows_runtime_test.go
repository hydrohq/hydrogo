package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/workflows"
	"github.com/hydrohq/hydrogo/migrations"
)

func newWorkflowTestServer(t *testing.T, ext *hydrogo.App, modules []string, workflowYAML map[string]string) (*serveApp, *httptest.Server) {
	t.Helper()
	root := t.TempDir()
	contentTypesDir := filepath.Join(root, "content-types")
	if err := os.MkdirAll(contentTypesDir, 0o750); err != nil {
		t.Fatal(err)
	}
	notesYAML := `id: wf_notes
label: Workflow Notes
public: true
access_rules:
  list: "public"
  read: "public"
  create: "public"
  update: "public"
  delete: "public"
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: tag, label: Tag, kind: text}
`
	if err := os.WriteFile(filepath.Join(contentTypesDir, "wf_notes.yaml"), []byte(notesYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	workflowsDir := filepath.Join(root, "workflows")
	if len(workflowYAML) > 0 {
		if err := os.MkdirAll(workflowsDir, 0o750); err != nil {
			t.Fatal(err)
		}
		for name, body := range workflowYAML {
			if err := os.WriteFile(filepath.Join(workflowsDir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	cfg := config.Config{
		Profile: "compact",
		HTTP:    config.HTTP{Address: "127.0.0.1:0"},
		Database: config.Database{
			Dialect: database.SQLite,
			DSN:     filepath.Join(root, "wf.sqlite"),
		},
		Media:           config.Media{Dir: filepath.Join(root, "media")},
		ContentTypesDir: contentTypesDir,
		WorkflowsDir:    workflowsDir,
		Modules:         modules,
		I18N:            config.I18N{Enabled: true, DefaultLocale: "en", Locales: []string{"en"}},
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app := &serveApp{
		ctx:     ctx,
		stop:    cancel,
		cfg:     cfg,
		devMode: true,
		modules: enabledModuleSet(cfg.Modules),
		logger:  newServeLogger(nil),
		extApp:  ext,
	}
	t.Cleanup(func() { _ = app.close() })

	if err := database.ApplyMigrations(ctx, mustOpenSQLite(t, cfg.Database.DSN), database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	for _, step := range []func() error{
		app.openDatabase,
		app.initAuth,
		app.initOptionalModules,
		app.initMedia,
		app.initAdminStudio,
		app.initWorkflows,
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}

	routes, err := app.routes()
	if err != nil {
		t.Fatal(err)
	}
	sc, err := app.serverConfig(routes)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.NewHandler(sc))
	t.Cleanup(ts.Close)
	return app, ts
}

func TestWorkflowModuleInactiveAddsNoRoutes(t *testing.T) {
	_, ts := newWorkflowTestServer(t, hydrogo.New(), []string{"auth", "collections"}, nil)
	resp, err := ts.Client().Get(ts.URL + "/api/v1/admin/workflows")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("inactive workflows route status = %d, want 404", resp.StatusCode)
	}
}

func TestWorkflowRuntimeTriggerDelayReplayAndAdminAPI(t *testing.T) {
	ext := hydrogo.New()
	var handlerCalls atomic.Int32
	var shouldFail atomic.Bool
	shouldFail.Store(true)

	if err := ext.WorkflowAction("enrich.member", func(ctx context.Context, rt *hydrogo.Runtime, input map[string]any) (map[string]any, error) {
		handlerCalls.Add(1)
		if rt == nil || rt.Records() == nil {
			return nil, errors.New("missing runtime records")
		}
		email, _ := input["email"].(string)
		return map[string]any{"tag": "vip:" + email}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := ext.WorkflowAction("flaky.step", func(_ context.Context, _ *hydrogo.Runtime, input map[string]any) (map[string]any, error) {
		if shouldFail.Load() {
			return nil, errors.New("temporary downstream failure")
		}
		return map[string]any{"ok": true, "note": input["note"]}, nil
	}); err != nil {
		t.Fatal(err)
	}

	yamlDefs := map[string]string{
		"welcome.yaml": `id: welcome-member
name: Welcome Member
trigger:
  event: member.registered
  manual: true
steps:
  - id: enrich
    action: go.handler
    handler: enrich.member
    input:
      email: "{{ event.email }}"
  - id: pause
    action: delay
    duration: 5ms
  - id: record
    action: record.create
    collection: wf_notes
    data:
      title: "{{ event.email }}"
      tag: "{{ steps.enrich.tag }}"
`,
		"flaky.yaml": `id: manual-flaky
name: Manual Flaky
trigger:
  manual: true
steps:
  - id: call
    action: go.handler
    handler: flaky.step
    input:
      note: "{{ event.note }}"
`,
		"digest.yaml": `id: cron-digest
name: Cron Digest
trigger:
  cron: "* * * * *"
steps:
  - id: wait
    action: delay
    duration: 1ms
`,
	}

	app, ts := newWorkflowTestServer(t, ext, []string{"auth", "members", "collections", "workflows"}, yamlDefs)
	client := ts.Client()

	// Create viewer and admin staff accounts.
	viewerUser, err := app.authSvc.CreateUser(context.Background(), "wf-viewer@example.com", "Amber-River7!Cedar", auth.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	adminUser, err := app.authSvc.CreateUser(context.Background(), "wf-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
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

	// Viewer cannot access workflow admin routes.
	vReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/admin/workflows", nil)
	vReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: viewerTok})
	vResp, err := client.Do(vReq)
	if err != nil {
		t.Fatal(err)
	}
	vResp.Body.Close()
	if vResp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer workflows status = %d, want 403", vResp.StatusCode)
	}

	// Admin can list workflow definitions.
	defResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/workflows", adminTok, "")
	if defResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /workflows status = %d", defResp.StatusCode)
	}
	var defBody struct {
		Data struct {
			Workflows []workflows.Definition `json:"workflows"`
		} `json:"data"`
	}
	if err := json.NewDecoder(defResp.Body).Decode(&defBody); err != nil {
		t.Fatal(err)
	}
	defResp.Body.Close()
	if len(defBody.Data.Workflows) != 3 {
		t.Fatalf("loaded workflows = %d, want 3", len(defBody.Data.Workflows))
	}

	// Member signup fires welcome-member workflow.
	regResp, err := client.Post(ts.URL+"/api/v1/mobile/member/auth/register", "application/json", strings.NewReader(`{"email":"ada@example.com","password":"Amber-River7!Cedar","device_id":"d1","platform":"ios"}`))
	if err != nil {
		t.Fatal(err)
	}
	regResp.Body.Close()
	if regResp.StatusCode != http.StatusOK {
		t.Fatalf("member register status = %d", regResp.StatusCode)
	}

	// Step 1 executes go.handler then waits on 5ms delay.
	processed, err := app.workflowEngine.RunOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("RunOnce #1 processed=%v err=%v", processed, err)
	}
	if handlerCalls.Load() != 1 {
		t.Fatalf("handlerCalls = %d, want 1", handlerCalls.Load())
	}

	// Wait past the 5ms delay and resume execution -> record.create finishes run.
	time.Sleep(15 * time.Millisecond)
	processed, err = app.workflowEngine.RunOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("RunOnce #2 processed=%v err=%v", processed, err)
	}

	runsResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/workflows/runs?workflow_id=welcome-member", adminTok, "")
	if runsResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /workflows/runs status = %d", runsResp.StatusCode)
	}
	var runsBody struct {
		Data struct {
			Runs []workflows.Run `json:"runs"`
		} `json:"data"`
	}
	if err := json.NewDecoder(runsResp.Body).Decode(&runsBody); err != nil {
		t.Fatal(err)
	}
	runsResp.Body.Close()
	if len(runsBody.Data.Runs) != 1 || runsBody.Data.Runs[0].Status != workflows.StatusCompleted {
		t.Fatalf("welcome-member runs = %+v", runsBody.Data.Runs)
	}
	welcomeRunID := runsBody.Data.Runs[0].ID

	// Inspect run detail and steps.
	detailResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/workflows/runs/"+welcomeRunID, adminTok, "")
	if detailResp.StatusCode != http.StatusOK {
		t.Fatalf("GET run detail status = %d", detailResp.StatusCode)
	}
	var detailBody struct {
		Data struct {
			Run   workflows.Run             `json:"run"`
			Steps []workflows.StepExecution `json:"steps"`
		} `json:"data"`
	}
	if err := json.NewDecoder(detailResp.Body).Decode(&detailBody); err != nil {
		t.Fatal(err)
	}
	detailResp.Body.Close()
	if len(detailBody.Data.Steps) != 3 {
		t.Fatalf("expected 3 executed steps, got %d", len(detailBody.Data.Steps))
	}

	// Trigger manual flaky workflow -> fails -> replay succeeds.
	trigResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/manual-flaky/trigger", adminTok, `{"note":"hello"}`)
	if trigResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /trigger status = %d", trigResp.StatusCode)
	}
	var trigBody struct {
		Data struct {
			Run workflows.Run `json:"run"`
		} `json:"data"`
	}
	if err := json.NewDecoder(trigResp.Body).Decode(&trigBody); err != nil {
		t.Fatal(err)
	}
	trigResp.Body.Close()
	flakyRunID := trigBody.Data.Run.ID

	if _, err := app.workflowEngine.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	failedRun, err := app.workflowStore.GetRun(context.Background(), flakyRunID)
	if err != nil || failedRun.Status != workflows.StatusFailed {
		t.Fatalf("expected failed status, got %+v err=%v", failedRun, err)
	}

	// Clear failure flag and replay via Admin HTTP API.
	shouldFail.Store(false)
	replayResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/workflows/runs/"+flakyRunID+"/replay", adminTok, "")
	if replayResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /replay status = %d", replayResp.StatusCode)
	}
	replayResp.Body.Close()

	if _, err := app.workflowEngine.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	replayedRun, err := app.workflowStore.GetRun(context.Background(), flakyRunID)
	if err != nil || replayedRun.Status != workflows.StatusCompleted {
		t.Fatalf("expected completed status after replay, got %+v err=%v", replayedRun, err)
	}

	// Cron workflow triggers once per minute and skips duplicate minute.
	minute := time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC)
	fireWorkflowCronsAt(context.Background(), app.workflowEngine, app.db, app.cfg.Database.Dialect, app.getTenantScopes, app.requireTenantScope, minute, app.logger)
	fireWorkflowCronsAt(context.Background(), app.workflowEngine, app.db, app.cfg.Database.Dialect, app.getTenantScopes, app.requireTenantScope, minute, app.logger)

	cronRuns, err := app.workflowStore.ListRuns(context.Background(), workflows.ListRunsFilter{WorkflowID: "cron-digest"})
	if err != nil || len(cronRuns) != 1 {
		t.Fatalf("cronRuns = %+v (len=%d), err=%v", cronRuns, len(cronRuns), err)
	}
}

func doStaffRequest(t *testing.T, client *http.Client, method, targetURL, sessionToken, body string) *http.Response {
	t.Helper()
	var req *http.Request
	var err error
	if body != "" {
		req, err = http.NewRequest(method, targetURL, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req, err = http.NewRequest(method, targetURL, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: sessionToken})
	if method != http.MethodGet && method != http.MethodHead {
		csrfTok, err := security.GenerateCSRFToken()
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: csrfTok})
		req.Header.Set(security.CSRFHeaderName, csrfTok)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestWorkflowRuntimeWhenAndTriggerFromGoRoute(t *testing.T) {
	ext := hydrogo.New()
	var vipCalls, stdCalls atomic.Int32

	if err := ext.WorkflowAction("vip.notify", func(_ context.Context, _ *hydrogo.Runtime, _ map[string]any) (map[string]any, error) {
		vipCalls.Add(1)
		return map[string]any{"notified": "vip"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := ext.WorkflowAction("std.notify", func(_ context.Context, _ *hydrogo.Runtime, _ map[string]any) (map[string]any, error) {
		stdCalls.Add(1)
		return map[string]any{"notified": "standard"}, nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := ext.Route("POST /api/v1/ext/checkout-notify", hydrogo.PublicAccess(), func(w http.ResponseWriter, r *http.Request) {
		rt, ok := hydrogo.RuntimeFromContext(r.Context())
		if !ok {
			http.Error(w, "missing runtime", http.StatusInternalServerError)
			return
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		runID, err := rt.TriggerWorkflow(r.Context(), "tier-router", payload)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		hydrogo.WriteData(w, http.StatusCreated, map[string]string{"run_id": runID}, nil)
	}, hydrogo.CSRFExempt()); err != nil {
		t.Fatal(err)
	}

	yamlDefs := map[string]string{
		"tier-router.yaml": `id: tier-router
name: Tier Router
trigger:
  manual: true
steps:
  - id: vip_bonus
    action: go.handler
    handler: vip.notify
    when: "event.total_cents >= 50000"
  - id: standard_notice
    action: go.handler
    handler: std.notify
    when: "steps.vip_bonus.skipped == true"
`,
	}

	app, ts := newWorkflowTestServer(t, ext, []string{"workflows"}, yamlDefs)
	client := ts.Client()

	triggerViaRoute := func(totalCents int) string {
		t.Helper()
		resp, err := client.Post(ts.URL+"/api/v1/ext/checkout-notify", "application/json", strings.NewReader(`{"total_cents":`+strconvItoa(totalCents)+`}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("checkout-notify status = %d", resp.StatusCode)
		}
		var body struct {
			Data struct {
				RunID string `json:"run_id"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Data.RunID == "" {
			t.Fatal("expected non-empty run_id from rt.TriggerWorkflow")
		}
		return body.Data.RunID
	}

	// Low-value trigger: skips VIP step, runs standard step.
	lowRunID := triggerViaRoute(20000)
	if worked, err := app.workflowEngine.RunOnce(context.Background()); err != nil || !worked {
		t.Fatalf("RunOnce low worked=%v err=%v", worked, err)
	}
	if vipCalls.Load() != 0 || stdCalls.Load() != 1 {
		t.Fatalf("after low trigger vipCalls=%d stdCalls=%d", vipCalls.Load(), stdCalls.Load())
	}
	lowSteps, err := app.workflowStore.ListSteps(context.Background(), lowRunID)
	if err != nil || len(lowSteps) != 2 {
		t.Fatalf("lowSteps=%+v err=%v", lowSteps, err)
	}
	if lowSteps[0].Status != workflows.StatusSkipped || lowSteps[1].Status != workflows.StatusCompleted {
		t.Fatalf("unexpected lowSteps: %+v", lowSteps)
	}

	// High-value trigger: runs VIP step, skips standard step.
	highRunID := triggerViaRoute(80000)
	if worked, err := app.workflowEngine.RunOnce(context.Background()); err != nil || !worked {
		t.Fatalf("RunOnce high worked=%v err=%v", worked, err)
	}
	if vipCalls.Load() != 1 || stdCalls.Load() != 1 {
		t.Fatalf("after high trigger vipCalls=%d stdCalls=%d", vipCalls.Load(), stdCalls.Load())
	}
	highSteps, err := app.workflowStore.ListSteps(context.Background(), highRunID)
	if err != nil || len(highSteps) != 2 {
		t.Fatalf("highSteps=%+v err=%v", highSteps, err)
	}
	if highSteps[0].Status != workflows.StatusCompleted || highSteps[1].Status != workflows.StatusSkipped {
		t.Fatalf("unexpected highSteps: %+v", highSteps)
	}
}

func strconvItoa(v int) string {
	return json.Number(func() string {
		b, _ := json.Marshal(v)
		return string(b)
	}()).String()
}
