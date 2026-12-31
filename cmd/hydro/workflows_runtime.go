package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/cron"
	"github.com/hydrohq/hydrogo/internal/database"
	jobsstore "github.com/hydrohq/hydrogo/internal/jobs/sqlstore"
	"github.com/hydrohq/hydrogo/internal/mailer"
	"github.com/hydrohq/hydrogo/internal/notify"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/workflows"
	workflowstore "github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
)

const (
	workflowWorkerPollInterval  = 500 * time.Millisecond
	maxWorkflowRunsBatchPerTick = 32
	maxWorkflowTriggerBodyBytes = 1 << 20 // 1 MiB
)

func (a *serveApp) initWorkflows() error {
	if a == nil || !a.modules["workflows"] {
		return nil
	}
	dir := a.resolveWorkflowsDir()
	defs, err := workflows.LoadDir(dir)
	if err != nil {
		return err
	}
	if defs == nil {
		defs = []workflows.Definition{}
	}

	store := workflowstore.Store{
		DB:                 a.db,
		Dialect:            a.cfg.Database.Dialect,
		RequireTenantScope: a.requireTenantScope,
	}

	var mailAdapter workflows.Mailer
	if a.smtpSender != nil {
		mailAdapter = workflowMailerAdapter{sender: a.smtpSender}
	}
	var recordAdapter workflows.RecordWriter
	if a.modules["collections"] {
		recordAdapter = workflowRecordAdapter{app: a}
	}

	workerID := "workflow-worker"
	if host, hErr := os.Hostname(); hErr == nil && strings.TrimSpace(host) != "" {
		workerID = strings.TrimSpace(host)
	}

	notifier := a.operationalNotifier()
	engine := &workflows.Engine{
		Definitions:     defs,
		DefinitionStore: store,
		Store:           store,
		Approvals:       store,
		Actions: workflows.ActionExecutor{
			Mailer:    mailAdapter,
			Records:   recordAdapter,
			GoActions: workflowGoActionAdapter{app: a},
		},
		Logger:   a.logger,
		WorkerID: workerID,
		OnRunFailed: func(ctx context.Context, run workflows.Run, stepID, errMsg string) {
			if a.realtimeHub == nil {
				return
			}
			_ = (extensionRealtimePublisher{app: a}).Publish(ctx, "staff:workflows", map[string]any{
				"event":       "workflow.failed",
				"run_id":      run.ID,
				"workflow_id": run.WorkflowID,
				"step_id":     stepID,
				"error":       errMsg,
			})
		},
		OnApprovalRequested: func(ctx context.Context, run workflows.Run, approval workflows.Approval) {
			a.publishApprovalEvent(ctx, "approval.requested", approval)
			if notifier != nil {
				_ = notifier.Send(ctx, notify.Message{
					Title: "Workflow approval needed: " + approval.Title,
					Body:  "Workflow " + approval.WorkflowID + " step " + approval.StepID + " is waiting for sign-off (" + approval.ID + ").",
				})
			}
		},
		OnApprovalDecided: func(ctx context.Context, run workflows.Run, approval workflows.Approval, decision workflows.ApprovalDecision) {
			a.publishApprovalEvent(ctx, "approval.decided", approval)
		},
		OnApprovalTimedOut: func(ctx context.Context, result workflows.ApprovalTimeoutResult) {
			ev := "approval.expired"
			if result.Escalated {
				ev = "approval.escalated"
			}
			a.publishApprovalEvent(ctx, ev, result.Approval)
		},
	}

	a.workflowDefs = defs
	a.workflowStore = store
	a.workflowEngine = engine
	return nil
}

func (a *serveApp) resolveWorkflowsDir() string {
	dir := strings.TrimSpace(a.cfg.WorkflowsDir)
	if dir == "" {
		dir = "workflows"
	}
	if !filepath.IsAbs(dir) && a.opts.runtime.configPath != nil {
		if cfgPath := strings.TrimSpace(*a.opts.runtime.configPath); cfgPath != "" {
			candidate := filepath.Join(filepath.Dir(cfgPath), dir)
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				return candidate
			}
		}
	}
	return dir
}

type workflowMailerAdapter struct {
	sender mailer.Sender
}

func (m workflowMailerAdapter) Send(ctx context.Context, to, subject, text string) error {
	if m.sender == nil {
		return mailer.ErrSenderRequired
	}
	return m.sender.Send(ctx, mailer.Message{
		To:      to,
		Subject: subject,
		Body:    text,
	})
}

type workflowRecordAdapter struct {
	app *serveApp
}

func (r workflowRecordAdapter) Create(ctx context.Context, collection string, data map[string]any) (string, error) {
	if r.app == nil {
		return "", errors.New("collections service unavailable")
	}
	rec, err := r.app.collectionService.CreateRecord(ctx, collection, data)
	if err != nil {
		return "", err
	}
	return rec.ID, nil
}

func (r workflowRecordAdapter) Update(ctx context.Context, collection, id string, data map[string]any) error {
	if r.app == nil {
		return errors.New("collections service unavailable")
	}
	return r.app.collectionService.InTransaction(ctx, func(tx collections.Service) error {
		stored, err := tx.GetRecord(ctx, collection, id)
		if err != nil {
			return err
		}
		merged := make(map[string]any, len(stored.Data)+len(data))
		for k, v := range stored.Data {
			merged[k] = v
		}
		for k, v := range data {
			if v == nil {
				delete(merged, k)
			} else {
				merged[k] = v
			}
		}
		_, err = tx.UpdateRecordVersion(ctx, collection, id, merged, stored.Version)
		return err
	})
}

type workflowGoActionAdapter struct {
	app *serveApp
}

func (g workflowGoActionAdapter) Resolve(name string) (func(ctx context.Context, input map[string]any) (map[string]any, error), bool) {
	if g.app == nil {
		return nil, false
	}
	fn, ok := g.app.extensionApp().WorkflowActionByName(name)
	if !ok || fn == nil {
		return nil, false
	}
	rt := g.app.extensionRuntime()
	return func(ctx context.Context, input map[string]any) (map[string]any, error) {
		return fn(hydrogo.WithRuntimeContext(ctx, rt), rt, input)
	}, true
}

func (a *serveApp) triggerWorkflowEvent(ctx context.Context, topic, eventID string, payload map[string]any) {
	if a == nil || !a.modules["workflows"] || a.workflowEngine == nil || a.cfg.SafeMode {
		return
	}
	if _, err := a.workflowEngine.TriggerEvent(ctx, topic, eventID, payload); err != nil && a.logger != nil {
		a.logger.WarnContext(ctx, "trigger workflow event failed", "topic", topic, "event_id", eventID, "error", err)
	}
}

func (a *serveApp) workflowRoutes() []router.Route {
	if a == nil || !a.modules["workflows"] || a.workflowEngine == nil {
		return nil
	}
	protected := func(pattern string, handler http.HandlerFunc) router.Route {
		return router.Route{
			Pattern:    pattern,
			Access:     router.Protected,
			Permission: auth.PermissionOperations,
			Handler:    handler,
		}
	}
	approvalRoute := func(pattern string, handler http.HandlerFunc) router.Route {
		return router.Route{
			Pattern: pattern,
			Access:  router.Protected,
			Handler: handler,
		}
	}
	return []router.Route{
		protected("GET /api/v1/admin/workflows", a.adminWorkflowsListHandler),
		protected("POST /api/v1/admin/workflows", a.adminWorkflowCreateHandler),
		protected("GET /api/v1/admin/workflows/runs", a.adminWorkflowRunsListHandler),
		protected("GET /api/v1/admin/workflows/runs/{id}", a.adminWorkflowRunGetHandler),
		protected("GET /api/v1/admin/workflows/{id}", a.adminWorkflowGetHandler),
		protected("PUT /api/v1/admin/workflows/{id}", a.adminWorkflowUpdateDraftHandler),
		protected("DELETE /api/v1/admin/workflows/{id}", a.adminWorkflowDeleteHandler),
		protected("POST /api/v1/admin/workflows/{id}/publish", a.adminWorkflowPublishHandler),
		protected("POST /api/v1/admin/workflows/{id}/toggle", a.adminWorkflowToggleHandler),
		protected("POST /api/v1/admin/workflows/{id}/versions/{version}/restore", a.adminWorkflowRestoreVersionHandler),
		protected("POST /api/v1/admin/workflows/{id}/trigger", a.adminWorkflowTriggerHandler),
		protected("POST /api/v1/admin/workflows/runs/{id}/replay", a.adminWorkflowReplayHandler),
		approvalRoute("GET /api/v1/admin/approvals", a.adminApprovalsListHandler),
		approvalRoute("GET /api/v1/admin/approvals/{id}", a.adminApprovalGetHandler),
		approvalRoute("POST /api/v1/admin/approvals/{id}/approve", a.adminApprovalDecideHandler(workflows.ApprovalDecisionApprove)),
		approvalRoute("POST /api/v1/admin/approvals/{id}/reject", a.adminApprovalDecideHandler(workflows.ApprovalDecisionReject)),
	}
}

func requireWorkflowAdmin(w http.ResponseWriter, r *http.Request) bool {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active || !auth.Can(user, auth.PermissionOperations) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return false
	}
	return true
}

func (a *serveApp) adminWorkflowRunsListHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 200 {
			api.WriteError(w, r, http.StatusBadRequest, "limit must be between 1 and 200", nil)
			return
		}
		limit = parsed
	}
	filter := workflows.ListRunsFilter{
		WorkflowID: strings.TrimSpace(r.URL.Query().Get("workflow_id")),
		Status:     workflows.Status(strings.TrimSpace(r.URL.Query().Get("status"))),
		Limit:      limit,
	}
	runs, err := a.workflowStore.ListRuns(r.Context(), filter)
	if err != nil {
		api.WriteInternalError(w, r, "could not list workflow runs", err)
		return
	}
	if runs == nil {
		runs = []workflows.Run{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{"runs": runs}, nil)
}

func (a *serveApp) adminWorkflowRunGetHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "workflow run id is required", nil)
		return
	}
	run, err := a.workflowStore.GetRun(r.Context(), id)
	if err != nil {
		if errors.Is(err, workflows.ErrRunNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "workflow run not found", nil)
			return
		}
		api.WriteInternalError(w, r, "could not load workflow run", err)
		return
	}
	steps, err := a.workflowStore.ListSteps(r.Context(), run.ID)
	if err != nil {
		api.WriteInternalError(w, r, "could not load workflow steps", err)
		return
	}
	if steps == nil {
		steps = []workflows.StepExecution{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{"run": run, "steps": steps}, nil)
}

func (a *serveApp) adminWorkflowTriggerHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "workflow id is required", nil)
		return
	}
	payload, useDraft, err := decodeWorkflowTriggerRequest(r)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errWorkflowBodyTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		api.WriteError(w, r, status, err.Error(), nil)
		return
	}
	if useDraft {
		var draftDef workflows.Definition
		if staticDef, ok := a.isStaticWorkflow(id); ok {
			draftDef = staticDef
		} else {
			stored, getErr := a.workflowStore.GetDefinition(r.Context(), id)
			if getErr != nil {
				if errors.Is(getErr, workflows.ErrDefinitionNotFound) {
					api.WriteError(w, r, http.StatusNotFound, "workflow definition not found", nil)
					return
				}
				api.WriteInternalError(w, r, "could not load workflow draft", getErr)
				return
			}
			draftDef = stored.Draft
		}
		run, startErr := a.workflowEngine.StartDraftRun(r.Context(), draftDef, payload)
		if startErr != nil {
			var valErr *workflows.ValidationError
			if errors.As(startErr, &valErr) {
				api.WriteError(w, r, http.StatusUnprocessableEntity, valErr.Error(), validationFieldsFromIssues(valErr.Issues))
				return
			}
			api.WriteError(w, r, http.StatusUnprocessableEntity, startErr.Error(), nil)
			return
		}
		api.WriteData(w, http.StatusCreated, map[string]any{"run": run}, nil)
		return
	}

	run, _, err := a.workflowEngine.StartRun(r.Context(), id, "manual", "", payload)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "unknown workflow") {
			api.WriteError(w, r, http.StatusNotFound, msg, nil)
			return
		}
		if strings.Contains(msg, "is disabled") {
			api.WriteError(w, r, http.StatusConflict, msg, nil)
			return
		}
		api.WriteInternalError(w, r, "could not start workflow run", err)
		return
	}
	api.WriteData(w, http.StatusCreated, map[string]any{"run": run}, nil)
}

func (a *serveApp) adminWorkflowReplayHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "workflow run id is required", nil)
		return
	}
	run, err := a.workflowEngine.ReplayRun(r.Context(), id)
	if err != nil {
		if errors.Is(err, workflows.ErrRunNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "workflow run not found", nil)
			return
		}
		if errors.Is(err, workflows.ErrRunNotReplayable) {
			api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
			return
		}
		api.WriteInternalError(w, r, "could not replay workflow run", err)
		return
	}
	api.WriteData(w, http.StatusOK, map[string]any{"run": run}, nil)
}

var errWorkflowBodyTooLarge = errors.New("request body exceeds size limit")

func decodeWorkflowTriggerRequest(r *http.Request) (map[string]any, bool, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWorkflowTriggerBodyBytes+1))
	if err != nil {
		return nil, false, errors.New("could not read request body")
	}
	if int64(len(body)) > maxWorkflowTriggerBodyBytes {
		return nil, false, errWorkflowBodyTooLarge
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "{}" {
		return map[string]any{}, false, nil
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
		return nil, false, errors.New("request body must be a JSON object")
	}
	useDraft, hasUseDraft := decoded["use_draft"].(bool)
	if hasUseDraft {
		if nested, ok := decoded["payload"].(map[string]any); ok {
			return nested, useDraft, nil
		}
		return map[string]any{}, useDraft, nil
	}
	if nested, ok := decoded["payload"].(map[string]any); ok && len(decoded) == 1 {
		return nested, false, nil
	}
	return decoded, false, nil
}

func runWorkflowWorker(ctx context.Context, engine *workflows.Engine, getScopes func() []tenant.Scope, requireTenantScope bool, logger *slog.Logger) {
	if engine == nil {
		return
	}
	ticker := time.NewTicker(workflowWorkerPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			drainWorkflowTick(ctx, engine, getScopes, requireTenantScope, logger)
		}
	}
}

func drainWorkflowTick(ctx context.Context, engine *workflows.Engine, getScopes func() []tenant.Scope, requireTenantScope bool, logger *slog.Logger) {
	runContexts := workflowTenantContexts(ctx, getScopes, requireTenantScope)
	for _, runCtx := range runContexts {
		if _, expErr := engine.ExpireDueApprovals(runCtx); expErr != nil && logger != nil && ctx.Err() == nil {
			logger.WarnContext(runCtx, "workflow approval expiry check failed", "error", expErr)
		}
		for i := 0; i < maxWorkflowRunsBatchPerTick; i++ {
			if ctx.Err() != nil {
				return
			}
			processed, err := engine.RunOnce(runCtx)
			if err != nil {
				if logger != nil && ctx.Err() == nil {
					logger.WarnContext(runCtx, "workflow worker execution error", "error", err)
				}
				break
			}
			if !processed {
				break
			}
		}
	}
}

func runWorkflowCronTriggers(ctx context.Context, engine *workflows.Engine, db *sql.DB, dialect database.Dialect, getScopes func() []tenant.Scope, requireTenantScope bool, now func() time.Time, logger *slog.Logger) {
	if engine == nil || db == nil {
		return
	}
	hasCron := engine.DefinitionStore != nil
	if !hasCron {
		for _, def := range engine.Definitions {
			if def.IsEnabled() && strings.TrimSpace(def.Trigger.Cron) != "" {
				hasCron = true
				break
			}
		}
	}
	if !hasCron {
		return
	}
	if now == nil {
		now = time.Now
	}
	for {
		wait := time.Until(now().UTC().Truncate(time.Minute).Add(time.Minute))
		if wait <= 0 || wait > time.Minute {
			wait = time.Minute
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		fireWorkflowCronsAt(ctx, engine, db, dialect, getScopes, requireTenantScope, now().UTC().Truncate(time.Minute), logger)
	}
}

func fireWorkflowCronsAt(ctx context.Context, engine *workflows.Engine, db *sql.DB, dialect database.Dialect, getScopes func() []tenant.Scope, requireTenantScope bool, minute time.Time, logger *slog.Logger) {
	if engine == nil || db == nil {
		return
	}
	store := jobsstore.Store{Dialect: dialect}
	minuteUTC := minute.UTC().Truncate(time.Minute)
	owner, _ := os.Hostname()
	if owner == "" {
		owner = "hydro"
	}
	if minuteUTC.Minute() == 0 {
		_ = store.PruneCronSlots(ctx, db, minuteUTC.Add(-2*time.Hour))
	}
	slotKeySuffix := minuteUTC.Format("200601021504")
	runContexts := workflowTenantContexts(ctx, getScopes, requireTenantScope)

	for _, runCtx := range runContexts {
		defs, err := engine.ActiveDefinitions(runCtx)
		if err != nil {
			if logger != nil {
				logger.WarnContext(runCtx, "list active workflow definitions failed", "error", err)
			}
			continue
		}
		tenantKey := "default"
		if scope, err := tenant.FromContext(runCtx); err == nil && scope.TenantID != "" {
			tenantKey = scope.TenantID
		}
		for _, def := range defs {
			specRaw := strings.TrimSpace(def.Trigger.Cron)
			if !def.IsEnabled() || specRaw == "" {
				continue
			}
			spec, err := cron.Parse(specRaw)
			if err != nil || !spec.Matches(minuteUTC) {
				continue
			}
			slotID := "workflow:" + tenantKey + ":" + def.ID + ":" + slotKeySuffix
			won, err := store.TryClaimCronSlot(ctx, db, slotID, def.ID, owner, minuteUTC, 24*time.Hour)
			if err != nil {
				if logger != nil {
					logger.WarnContext(runCtx, "workflow cron slot claim failed", "workflow", def.ID, "error", err)
				}
				continue
			}
			if !won {
				continue
			}
			eventID := "cron-" + def.ID + "-" + slotKeySuffix
			payload := map[string]any{
				"scheduled_at": minuteUTC.Format(time.RFC3339),
			}
			if _, _, err := engine.StartRun(runCtx, def.ID, "cron", eventID, payload); err != nil && logger != nil {
				logger.WarnContext(runCtx, "workflow cron start failed", "workflow", def.ID, "error", err)
			}
		}
	}
}

func workflowTenantContexts(ctx context.Context, getScopes func() []tenant.Scope, requireTenantScope bool) []context.Context {
	if !requireTenantScope {
		return []context.Context{ctx}
	}
	if getScopes == nil {
		return nil
	}
	scopes := getScopes()
	out := make([]context.Context, 0, len(scopes))
	for _, scope := range scopes {
		out = append(out, tenant.WithScope(ctx, scope))
	}
	return out
}
