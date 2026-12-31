package workflows

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultLeaseDuration = 30 * time.Second
	defaultRetryBackoff  = 30 * time.Second
	maxRunErrorBytes     = 1024
	draftDefStateKey     = "__workflow_def"
)

// Engine executes durable workflow runs from YAML or stored DAG definitions and persists
// step-level state transitions in Store.
type Engine struct {
	Definitions         []Definition
	DefinitionStore     DefinitionStore
	Store               Store
	Approvals           ApprovalStore
	Actions             ActionExecutor
	Logger              *slog.Logger
	Now                 func() time.Time
	WorkerID            string
	Lease               time.Duration
	OnRunFailed         func(ctx context.Context, run Run, stepID, errMsg string)
	OnApprovalRequested func(ctx context.Context, run Run, approval Approval)
	OnApprovalDecided   func(ctx context.Context, run Run, approval Approval, decision ApprovalDecision)
	OnApprovalTimedOut  func(ctx context.Context, result ApprovalTimeoutResult)
}

func (e Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e Engine) workerID() string {
	if strings.TrimSpace(e.WorkerID) != "" {
		return e.WorkerID
	}
	return "workflow-worker"
}

func (e Engine) lease() time.Duration {
	if e.Lease > 0 {
		return e.Lease
	}
	return defaultLeaseDuration
}

func (e Engine) definitionByID(ctx context.Context, id string) (Definition, bool) {
	for _, d := range e.Definitions {
		if d.ID == id {
			return d, true
		}
	}
	if e.DefinitionStore != nil {
		if d, ok, err := e.DefinitionStore.GetPublishedDefinition(ctx, id); err == nil && ok {
			return d, true
		}
	}
	return Definition{}, false
}

// ActiveDefinitions returns static YAML definitions merged with published SQL definitions.
// Static definitions take precedence if an ID appears in both sources.
func (e Engine) ActiveDefinitions(ctx context.Context) ([]Definition, error) {
	out := make([]Definition, 0, len(e.Definitions))
	seen := make(map[string]struct{}, len(e.Definitions))
	for _, d := range e.Definitions {
		out = append(out, d)
		seen[d.ID] = struct{}{}
	}
	if e.DefinitionStore != nil {
		dbDefs, err := e.DefinitionStore.ListPublishedDefinitions(ctx)
		if err != nil {
			return nil, err
		}
		for _, d := range dbDefs {
			if _, exists := seen[d.ID]; exists {
				continue
			}
			out = append(out, d)
		}
	}
	return out, nil
}

// StartRun persists a new durable run for workflowID. If triggerEventID is
// non-empty and a run already exists for (tenant, workflowID, triggerEventID),
// it returns the existing run with created=false.
func (e Engine) StartRun(ctx context.Context, workflowID, triggerTopic, triggerEventID string, payload map[string]any) (Run, bool, error) {
	if e.Store == nil {
		return Run{}, false, errors.New("workflow store is required")
	}
	def, ok := e.definitionByID(ctx, workflowID)
	if !ok {
		return Run{}, false, fmt.Errorf("unknown workflow %q", workflowID)
	}
	if !def.IsEnabled() {
		return Run{}, false, fmt.Errorf("workflow %q is disabled", workflowID)
	}
	if payload == nil {
		payload = map[string]any{}
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return Run{}, false, err
	}
	now := e.now()
	run := Run{
		ID:               newWorkflowID("wfr_"),
		WorkflowID:       def.ID,
		TriggerTopic:     strings.TrimSpace(triggerTopic),
		TriggerEventID:   strings.TrimSpace(triggerEventID),
		Status:           StatusPending,
		PayloadJSON:      string(payloadBytes),
		StateJSON:        "{}",
		CurrentStepIndex: 0,
		CurrentStepID:    def.Steps[0].ID,
		Attempts:         0,
		NextRunAt:        now,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	return e.Store.CreateRun(ctx, run)
}

// StartDraftRun starts a manual test run using an explicit validated Definition snapshot
// stored inside StateJSON so editors can test-run drafts without altering live traffic.
func (e Engine) StartDraftRun(ctx context.Context, def Definition, payload map[string]any) (Run, error) {
	if e.Store == nil {
		return Run{}, errors.New("workflow store is required")
	}
	if err := ValidateDefinition(def); err != nil {
		return Run{}, err
	}
	if payload == nil {
		payload = map[string]any{}
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return Run{}, err
	}
	stateBytes, err := json.Marshal(map[string]any{draftDefStateKey: def})
	if err != nil {
		return Run{}, err
	}
	now := e.now()
	run, _, err := e.Store.CreateRun(ctx, Run{
		ID:               newWorkflowID("wfr_"),
		WorkflowID:       def.ID,
		TriggerTopic:     "manual_test",
		Status:           StatusPending,
		PayloadJSON:      string(payloadBytes),
		StateJSON:        string(stateBytes),
		CurrentStepIndex: 0,
		CurrentStepID:    def.Steps[0].ID,
		Attempts:         0,
		NextRunAt:        now,
		CreatedAt:        now,
		UpdatedAt:        now,
	})
	return run, err
}

// TriggerEvent starts every enabled workflow subscribed to topic.
func (e Engine) TriggerEvent(ctx context.Context, topic, eventID string, payload map[string]any) (int, error) {
	if e.Store == nil {
		return 0, nil
	}
	defs, err := e.ActiveDefinitions(ctx)
	if err != nil {
		return 0, err
	}
	started := 0
	for _, def := range defs {
		if !def.IsEnabled() || strings.TrimSpace(def.Trigger.Event) != topic {
			continue
		}
		_, created, err := e.StartRun(ctx, def.ID, topic, eventID, payload)
		if err != nil {
			return started, err
		}
		if created {
			started++
		}
	}
	return started, nil
}

// RunOnce claims at most one due run for the tenant in ctx and advances it
// until it completes, enters waiting (delay), retries later, or fails.
func (e Engine) RunOnce(ctx context.Context) (bool, error) {
	if e.Store == nil {
		return false, nil
	}
	now := e.now()
	run, token, ok, err := e.Store.ClaimDueRun(ctx, e.workerID(), now, e.lease())
	if err != nil || !ok {
		return false, err
	}

	payload := decodeJSONMap(run.PayloadJSON)
	stepsState := decodeJSONMap(run.StateJSON)
	def, found := e.resolveRunDefinition(ctx, run.WorkflowID, stepsState)
	if !found {
		doneAt := e.now()
		_ = e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusFailed, run.CurrentStepIndex, run.CurrentStepID, run.StateJSON, doneAt, run.Attempts, "workflow definition not found", &doneAt)
		if e.OnRunFailed != nil {
			e.OnRunFailed(ctx, run, run.CurrentStepID, "workflow definition not found")
		}
		return true, nil
	}

	stepVars := stripInternalStepState(stepsState)
	visited := 0
	for idx := run.CurrentStepIndex; idx >= 0 && idx < len(def.Steps); {
		if err := ctx.Err(); err != nil {
			nextAt := e.now()
			ckptCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = e.Store.CheckpointRun(ckptCtx, run.ID, e.workerID(), token, StatusWaiting, idx, def.Steps[idx].ID, marshalJSONMap(stepsState), nextAt, run.Attempts, "", nil)
			cancel()
			return false, err
		}
		visited++
		if visited > MaxStepsPerWorkflow {
			doneAt := e.now()
			errMsg := "workflow exceeded maximum step hops"
			err := e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusFailed, idx, def.Steps[idx].ID, marshalJSONMap(stepsState), doneAt, run.Attempts+1, errMsg, &doneAt)
			if err == nil && e.OnRunFailed != nil {
				e.OnRunFailed(ctx, run, def.Steps[idx].ID, errMsg)
			}
			return true, err
		}

		step := def.Steps[idx]
		action := strings.TrimSpace(step.Action)
		stepStart := e.now()
		vars := map[string]any{
			"event": payload,
			"steps": stepVars,
			"run": map[string]any{
				"id":          run.ID,
				"workflow_id": run.WorkflowID,
			},
		}

		var (
			out     map[string]any
			delay   *delaySignal
			execErr error
		)

		if action != "if_else" && action != "filter" && strings.TrimSpace(step.When) != "" {
			matched, condErr := EvalCondition(step.When, vars)
			if condErr != nil {
				execErr = fmt.Errorf("evaluate when condition: %w", condErr)
			} else if !matched {
				skipOut := map[string]any{"skipped": true}
				stepsState[step.ID] = skipOut
				stepVars[step.ID] = skipOut
				skippedAt := e.now()
				_ = e.Store.UpsertStep(ctx, StepExecution{
					ID:         newWorkflowID("wfs_"),
					TenantID:   run.TenantID,
					RunID:      run.ID,
					StepIndex:  idx,
					StepID:     step.ID,
					Action:     step.Action,
					Status:     StatusSkipped,
					Attempt:    0,
					OutputJSON: marshalJSONMap(skipOut),
					StartedAt:  stepStart,
					FinishedAt: &skippedAt,
				})
				run.Attempts = 0
				idx = resolveNextStepIndex(def, idx, step.Next)
				continue
			}
		}

		if action == "approval" {
			return e.suspendForApproval(ctx, def, run, idx, step, payload, vars, stepsState, stepStart, token)
		}

		var targetEdge = step.Next
		switch action {
		case "if_else":
			matched, condErr := EvalCondition(step.When, vars)
			if condErr != nil {
				execErr = fmt.Errorf("evaluate if_else condition: %w", condErr)
			} else {
				branch := "false"
				targetEdge = step.OnFalse
				if matched {
					branch = "true"
					targetEdge = step.OnTrue
				}
				out = map[string]any{"branch": branch, "matched": matched}
			}
		case "filter":
			matched, condErr := EvalCondition(step.When, vars)
			if condErr != nil {
				execErr = fmt.Errorf("evaluate filter condition: %w", condErr)
			} else if !matched {
				skipOut := map[string]any{"passed": false, "halted": true}
				stepsState[step.ID] = skipOut
				skippedAt := e.now()
				_ = e.Store.UpsertStep(ctx, StepExecution{
					ID:         newWorkflowID("wfs_"),
					TenantID:   run.TenantID,
					RunID:      run.ID,
					StepIndex:  idx,
					StepID:     step.ID,
					Action:     step.Action,
					Status:     StatusSkipped,
					Attempt:    run.Attempts + 1,
					OutputJSON: marshalJSONMap(skipOut),
					StartedAt:  stepStart,
					FinishedAt: &skippedAt,
				})
				doneAt := e.now()
				return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusCompleted, len(def.Steps), "", marshalJSONMap(stepsState), doneAt, 0, "", &doneAt)
			} else {
				out = map[string]any{"passed": true}
			}
		default:
			out, delay, execErr = e.executeStepOrError(ctx, step, vars, execErr)
		}

		attempt := run.Attempts + 1

		if execErr != nil {
			errMsg := truncateError(execErr.Error())
			maxAttempts := step.Retry.MaxAttempts
			if maxAttempts < 1 {
				maxAttempts = 1
			}
			_ = e.Store.UpsertStep(ctx, StepExecution{
				ID:         newWorkflowID("wfs_"),
				TenantID:   run.TenantID,
				RunID:      run.ID,
				StepIndex:  idx,
				StepID:     step.ID,
				Action:     step.Action,
				Status:     StatusFailed,
				Attempt:    attempt,
				OutputJSON: marshalJSONMap(out),
				LastError:  errMsg,
				StartedAt:  stepStart,
			})
			if attempt < maxAttempts {
				backoff := stepBackoff(step.Retry) * time.Duration(1<<(attempt-1))
				nextAt := e.now().Add(backoff)
				return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusWaiting, idx, step.ID, marshalJSONMap(stepsState), nextAt, attempt, errMsg, nil)
			}
			doneAt := e.now()
			err := e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusFailed, idx, step.ID, marshalJSONMap(stepsState), doneAt, attempt, errMsg, &doneAt)
			if err == nil && e.OnRunFailed != nil {
				e.OnRunFailed(ctx, run, step.ID, errMsg)
			}
			return true, err
		}

		if out == nil {
			out = map[string]any{}
		}
		stepsState[step.ID] = out
		stepVars[step.ID] = out
		finishedAt := e.now()
		_ = e.Store.UpsertStep(ctx, StepExecution{
			ID:         newWorkflowID("wfs_"),
			TenantID:   run.TenantID,
			RunID:      run.ID,
			StepIndex:  idx,
			StepID:     step.ID,
			Action:     step.Action,
			Status:     StatusCompleted,
			Attempt:    attempt,
			OutputJSON: marshalJSONMap(out),
			StartedAt:  stepStart,
			FinishedAt: &finishedAt,
		})

		nextIdx := resolveNextStepIndex(def, idx, targetEdge)
		run.Attempts = 0
		if delay != nil {
			nextStepID := ""
			if nextIdx >= 0 && nextIdx < len(def.Steps) {
				nextStepID = def.Steps[nextIdx].ID
			}
			nextAt := e.now().Add(delay.Duration)
			return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusWaiting, nextIdx, nextStepID, marshalJSONMap(stepsState), nextAt, 0, "", nil)
		}
		if nextIdx >= 0 && nextIdx < len(def.Steps) {
			if advancer, ok := e.Store.(interface {
				AdvanceStep(context.Context, string, string, string, int, string, string) error
			}); ok {
				if err := advancer.AdvanceStep(ctx, run.ID, e.workerID(), token, nextIdx, def.Steps[nextIdx].ID, marshalJSONMap(stepsState)); err != nil {
					return true, err
				}
			}
		}
		idx = nextIdx
	}

	doneAt := e.now()
	return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusCompleted, len(def.Steps), "", marshalJSONMap(stepsState), doneAt, 0, "", &doneAt)
}

func (e Engine) resolveRunDefinition(ctx context.Context, workflowID string, stepsState map[string]any) (Definition, bool) {
	if raw, ok := stepsState[draftDefStateKey]; ok && raw != nil {
		if encoded, err := json.Marshal(raw); err == nil {
			var def Definition
			if uErr := json.Unmarshal(encoded, &def); uErr == nil && len(def.Steps) > 0 {
				return def, true
			}
		}
	}
	return e.definitionByID(ctx, workflowID)
}

func stripInternalStepState(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for k, v := range src {
		if k == draftDefStateKey {
			continue
		}
		out[k] = v
	}
	return out
}

// ReplayRun resets a failed run to pending at its failed step without re-running
// previously completed steps.
func (e Engine) ReplayRun(ctx context.Context, runID string) (Run, error) {
	if e.Store == nil {
		return Run{}, errors.New("workflow store is required")
	}
	return e.Store.ReplayRun(ctx, runID, e.now())
}

// DecideApproval records an authorized staff decision on a pending approval,
// resumes or cancels the underlying workflow run atomically, and notifies hooks.
func (e Engine) DecideApproval(ctx context.Context, approvalID string, principal ApproverPrincipal, decision, comment string, expectedVersion int, idempotencyKey string) (Approval, ApprovalDecision, Run, bool, error) {
	if e.Approvals == nil {
		return Approval{}, ApprovalDecision{}, Run{}, false, errors.New("workflow approval store is required")
	}
	normDecision := strings.ToLower(strings.TrimSpace(decision))
	if normDecision != ApprovalDecisionApprove && normDecision != ApprovalDecisionReject {
		return Approval{}, ApprovalDecision{}, Run{}, false, fmt.Errorf("invalid approval decision %q", decision)
	}
	var (
		nextStepID    string
		nextStepIndex int
		hasNextIndex  bool
	)
	if existing, err := e.Approvals.GetApproval(ctx, approvalID); err == nil {
		var stateMap map[string]any
		if e.Store != nil {
			if run, rErr := e.Store.GetRun(ctx, existing.RunID); rErr == nil {
				stateMap = decodeJSONMap(run.StateJSON)
			}
		}
		if def, found := e.resolveRunDefinition(ctx, existing.WorkflowID, stateMap); found && existing.StepIndex >= 0 && existing.StepIndex < len(def.Steps) {
			nextIdx := resolveNextStepIndex(def, existing.StepIndex, def.Steps[existing.StepIndex].Next)
			nextStepIndex = nextIdx
			hasNextIndex = true
			if nextIdx >= 0 && nextIdx < len(def.Steps) {
				nextStepID = def.Steps[nextIdx].ID
			}
		}
	}
	updated, dec, run, recorded, err := e.Approvals.RecordApprovalDecision(ctx, RecordDecisionParams{
		ApprovalID:       approvalID,
		Principal:        principal,
		Decision:         normDecision,
		Comment:          comment,
		ExpectedVersion:  expectedVersion,
		IdempotencyKey:   idempotencyKey,
		NextStepIndex:    nextStepIndex,
		HasNextStepIndex: hasNextIndex,
		NextStepID:       nextStepID,
		Now:              e.now(),
	})
	if err != nil {
		return Approval{}, ApprovalDecision{}, Run{}, false, err
	}
	if recorded && e.OnApprovalDecided != nil {
		e.OnApprovalDecided(ctx, run, updated, dec)
	}
	return updated, dec, run, recorded, nil
}

// ExpireDueApprovals expires or escalates overdue pending approvals.
func (e Engine) ExpireDueApprovals(ctx context.Context) (int, error) {
	if e.Approvals == nil {
		return 0, nil
	}
	results, err := e.Approvals.ExpireDueApprovals(ctx, e.now())
	if err != nil {
		return 0, err
	}
	for _, res := range results {
		if e.OnApprovalTimedOut != nil {
			e.OnApprovalTimedOut(ctx, res)
		}
	}
	return len(results), nil
}

func (e Engine) suspendForApproval(ctx context.Context, def Definition, run Run, idx int, step Step, payload, vars, stepsState map[string]any, stepStart time.Time, token string) (bool, error) {
	if e.Approvals == nil {
		errMsg := "workflow approval store is not configured"
		doneAt := e.now()
		_ = e.Store.UpsertStep(ctx, StepExecution{
			ID:        newWorkflowID("wfs_"),
			TenantID:  run.TenantID,
			RunID:     run.ID,
			StepIndex: idx,
			StepID:    step.ID,
			Action:    step.Action,
			Status:    StatusFailed,
			Attempt:   run.Attempts + 1,
			LastError: errMsg,
			StartedAt: stepStart,
		})
		err := e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusFailed, idx, step.ID, marshalJSONMap(stepsState), doneAt, run.Attempts+1, errMsg, &doneAt)
		if err == nil && e.OnRunFailed != nil {
			e.OnRunFailed(ctx, run, step.ID, errMsg)
		}
		return true, err
	}

	now := e.now()
	title := strings.TrimSpace(RenderString(step.TitleTemplate, vars))
	if title == "" {
		baseName := strings.TrimSpace(def.Name)
		if baseName == "" {
			baseName = def.ID
		}
		title = fmt.Sprintf("%s — %s", baseName, step.ID)
	}
	summary := buildApprovalSummary(step.SummaryFields, payload, vars)
	minApprovals := step.MinApprovals
	if minApprovals < 1 {
		minApprovals = 1
	}
	var expiresAt *time.Time
	if rawTimeout := strings.TrimSpace(step.Timeout); rawTimeout != "" {
		if dur, parseErr := time.ParseDuration(rawTimeout); parseErr == nil && dur > 0 {
			exp := now.Add(dur)
			expiresAt = &exp
		}
	}

	approval := Approval{
		ID:                     newWorkflowID("wfa_"),
		TenantID:               run.TenantID,
		RunID:                  run.ID,
		WorkflowID:             def.ID,
		StepIndex:              idx,
		StepID:                 step.ID,
		Title:                  title,
		Summary:                summary,
		ApproverRoles:          cloneStrings(step.ApproverRoles),
		ApproverPermissions:    cloneStrings(step.ApproverPermissions),
		ApproverUsers:          cloneStrings(step.ApproverUsers),
		MinApprovals:           minApprovals,
		Status:                 ApprovalPending,
		RequireCommentOnReject: step.ShouldRequireCommentOnReject(),
		OnTimeout:              strings.ToLower(strings.TrimSpace(step.OnTimeout)),
		EscalateRoles:          cloneStrings(step.EscalateRoles),
		ExpiresAt:              expiresAt,
		Version:                1,
		CreatedAt:              now,
		UpdatedAt:              now,
	}

	saved, created, err := e.Approvals.CreateOrGetApproval(ctx, approval)
	if err != nil {
		errMsg := truncateError(err.Error())
		return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusWaiting, idx, step.ID, marshalJSONMap(stepsState), now.Add(defaultRetryBackoff), run.Attempts+1, errMsg, nil)
	}
	if !created && saved.Status != ApprovalPending {
		stepOut := map[string]any{
			"approval_id": saved.ID,
			"status":      string(saved.Status),
		}
		stepsState[step.ID] = stepOut
		if saved.Status == ApprovalApproved {
			nextIdx := resolveNextStepIndex(def, idx, step.Next)
			if nextIdx >= 0 && nextIdx < len(def.Steps) {
				return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusWaiting, nextIdx, def.Steps[nextIdx].ID, marshalJSONMap(stepsState), now, 0, "", nil)
			}
			doneAt := e.now()
			return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusCompleted, len(def.Steps), "", marshalJSONMap(stepsState), doneAt, 0, "", &doneAt)
		}
		doneAt := e.now()
		status := StatusFailed
		if saved.Status == ApprovalRejected || saved.Status == ApprovalExpired {
			status = StatusCancelled
		}
		return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, status, idx, step.ID, marshalJSONMap(stepsState), doneAt, run.Attempts, "approval "+string(saved.Status), &doneAt)
	}

	stepOut := map[string]any{
		"approval_id": saved.ID,
		"status":      string(saved.Status),
	}
	stepsState[step.ID] = stepOut
	_ = e.Store.UpsertStep(ctx, StepExecution{
		ID:         newWorkflowID("wfs_"),
		TenantID:   run.TenantID,
		RunID:      run.ID,
		StepIndex:  idx,
		StepID:     step.ID,
		Action:     step.Action,
		Status:     StatusWaitingApproval,
		Attempt:    run.Attempts + 1,
		OutputJSON: marshalJSONMap(stepOut),
		StartedAt:  stepStart,
	})

	if err := e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusWaitingApproval, idx, step.ID, marshalJSONMap(stepsState), now, 0, "", nil); err != nil {
		return true, err
	}
	if created && e.OnApprovalRequested != nil {
		e.OnApprovalRequested(ctx, run, saved)
	}
	return true, nil
}

func buildApprovalSummary(fields []string, payload, vars map[string]any) map[string]any {
	out := make(map[string]any)
	if len(fields) == 0 {
		for k, v := range payload {
			if len(out) >= 12 {
				break
			}
			out[k] = v
		}
		return out
	}
	for _, field := range fields {
		key := strings.TrimSpace(field)
		if key == "" {
			continue
		}
		if val, ok := lookupDotPath(vars, key); ok {
			out[key] = val
			continue
		}
		if val, ok := lookupDotPath(payload, key); ok {
			out[key] = val
		}
	}
	return out
}

func (e Engine) executeStepOrError(ctx context.Context, step Step, vars map[string]any, preErr error) (map[string]any, *delaySignal, error) {
	if preErr != nil {
		return nil, nil, preErr
	}
	return e.executeStepRecovered(ctx, step, vars)
}

func (e Engine) executeStepRecovered(ctx context.Context, step Step, vars map[string]any) (out map[string]any, delay *delaySignal, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("step panicked: %v", rec)
		}
	}()
	return e.Actions.Execute(ctx, step, vars)
}

func stepBackoff(policy RetryPolicy) time.Duration {
	if strings.TrimSpace(policy.Backoff) != "" {
		if d, err := time.ParseDuration(strings.TrimSpace(policy.Backoff)); err == nil && d > 0 {
			return d
		}
	}
	return defaultRetryBackoff
}

func decodeJSONMap(raw string) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		return map[string]any{}
	}
	return out
}

func marshalJSONMap(m map[string]any) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func truncateError(msg string) string {
	trimmed := strings.TrimSpace(msg)
	if len(trimmed) <= maxRunErrorBytes {
		return trimmed
	}
	s := trimmed[:maxRunErrorBytes]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func newWorkflowID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(b)
}
