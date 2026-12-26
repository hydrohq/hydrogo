package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

// contentActionIdempotency returns the process-wide store for action retries,
// creating it on first use.
func (a *serveApp) contentActionIdempotency() contenttypes.ActionIdempotency {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if a.actionIdempotency == nil {
		a.actionIdempotency = contenttypes.NewMemoryIdempotency()
	}
	return a.actionIdempotency
}

// contentActionOptions wires the declarative actions a content type declares
// to the workflow engine and Go action registry.
type contentActionOptions struct {
	Runner         contenttypes.ActionRunner
	Idempotency    contenttypes.ActionIdempotency
	SavedViews     *contenttypes.SavedViewStore
	Notes          *contenttypes.NoteStore
	NoteEvents     contenttypes.NoteEventEmitter
	Communications contenttypes.CommunicationStore
	Favorites      *contenttypes.FavoriteStore
	InboundComms   *contenttypes.InboundCommStore
}

// contentActionRunner executes a content type's declarative actions: a
// workflow target starts a durable run, a handler target calls a Go action
// registered on the app.
type contentActionRunner struct {
	app *serveApp
}

var errNoActionTarget = errors.New("action has no target")

func (r contentActionRunner) RunAction(ctx context.Context, workflowID, handler string, payload map[string]any) (map[string]any, error) {
	if r.app == nil {
		return nil, errors.New("actions are not configured")
	}
	switch {
	case workflowID != "":
		if r.app.workflowEngine == nil {
			return nil, hydrogo.ErrWorkflowsDisabled
		}
		run, _, err := r.app.workflowEngine.StartRun(ctx, workflowID, "content.action", "", payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"run_id": run.ID, "workflow_id": run.WorkflowID, "status": string(run.Status)}, nil
	case handler != "":
		action, ok := workflowGoActionAdapter{app: r.app}.Resolve(handler)
		if !ok {
			return nil, fmt.Errorf("unknown Go action %q", handler)
		}
		return action(ctx, payload)
	default:
		return nil, errNoActionTarget
	}
}
