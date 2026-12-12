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
)

const (
	defaultLeaseDuration = 30 * time.Second
	defaultRetryBackoff  = 30 * time.Second
	maxRunErrorBytes     = 1024
)

// Engine executes durable workflow runs from YAML definitions and persists
// step-level state transitions in Store.
type Engine struct {
	Definitions []Definition
	Store       Store
	Actions     ActionExecutor
	Logger      *slog.Logger
	Now         func() time.Time
	WorkerID    string
	Lease       time.Duration
	OnRunFailed func(ctx context.Context, run Run, stepID, errMsg string)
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

func (e Engine) definitionByID(id string) (Definition, bool) {
	for _, d := range e.Definitions {
		if d.ID == id {
			return d, true
		}
	}
	return Definition{}, false
}

// StartRun persists a new durable run for workflowID. If triggerEventID is
// non-empty and a run already exists for (tenant, workflowID, triggerEventID),
// it returns the existing run with created=false.
func (e Engine) StartRun(ctx context.Context, workflowID, triggerTopic, triggerEventID string, payload map[string]any) (Run, bool, error) {
	if e.Store == nil {
		return Run{}, false, errors.New("workflow store is required")
	}
	def, ok := e.definitionByID(workflowID)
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

// TriggerEvent starts every enabled workflow subscribed to topic.
func (e Engine) TriggerEvent(ctx context.Context, topic, eventID string, payload map[string]any) (int, error) {
	if e.Store == nil {
		return 0, nil
	}
	started := 0
	for _, def := range e.Definitions {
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
	def, found := e.definitionByID(run.WorkflowID)
	if !found {
		doneAt := e.now()
		_ = e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusFailed, run.CurrentStepIndex, run.CurrentStepID, run.StateJSON, doneAt, run.Attempts, "workflow definition not found", &doneAt)
		if e.OnRunFailed != nil {
			e.OnRunFailed(ctx, run, run.CurrentStepID, "workflow definition not found")
		}
		return true, nil
	}

	payload := decodeJSONMap(run.PayloadJSON)
	stepsState := decodeJSONMap(run.StateJSON)

	for idx := run.CurrentStepIndex; idx < len(def.Steps); idx++ {
		step := def.Steps[idx]
		stepStart := e.now()
		vars := map[string]any{
			"event": payload,
			"steps": stepsState,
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
		if strings.TrimSpace(step.When) != "" {
			matched, condErr := EvalCondition(step.When, vars)
			if condErr != nil {
				execErr = fmt.Errorf("evaluate when condition: %w", condErr)
			} else if !matched {
				skipOut := map[string]any{"skipped": true}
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
					Attempt:    0,
					OutputJSON: marshalJSONMap(skipOut),
					StartedAt:  stepStart,
					FinishedAt: &skippedAt,
				})
				run.Attempts = 0
				continue
			}
		}

		out, delay, execErr = e.executeStepOrError(ctx, step, vars, execErr)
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

		nextIdx := idx + 1
		run.Attempts = 0
		if delay != nil {
			nextStepID := ""
			if nextIdx < len(def.Steps) {
				nextStepID = def.Steps[nextIdx].ID
			}
			nextAt := e.now().Add(delay.Duration)
			return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusWaiting, nextIdx, nextStepID, marshalJSONMap(stepsState), nextAt, 0, "", nil)
		}
	}

	doneAt := e.now()
	return true, e.Store.CheckpointRun(ctx, run.ID, e.workerID(), token, StatusCompleted, len(def.Steps), "", marshalJSONMap(stepsState), doneAt, 0, "", &doneAt)
}

// ReplayRun resets a failed run to pending at its failed step without re-running
// previously completed steps.
func (e Engine) ReplayRun(ctx context.Context, runID string) (Run, error) {
	if e.Store == nil {
		return Run{}, errors.New("workflow store is required")
	}
	return e.Store.ReplayRun(ctx, runID, e.now())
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
	return trimmed[:maxRunErrorBytes]
}

func newWorkflowID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(b)
}
