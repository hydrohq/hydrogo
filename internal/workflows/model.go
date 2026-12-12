package workflows

import (
	"context"
	"errors"
	"time"
)

type Status string

const (
	StatusPending   Status = "pending"
	StatusRunning   Status = "running"
	StatusWaiting   Status = "waiting"
	StatusSkipped   Status = "skipped"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

var (
	ErrRunNotFound      = errors.New("workflow run not found")
	ErrRunNotReplayable = errors.New("only failed workflow runs can be replayed")
	ErrLeaseLost        = errors.New("workflow run lease lost")
)

// Run represents one durable execution instance of a workflow Definition.
type Run struct {
	ID               string     `json:"id"`
	TenantID         string     `json:"tenant_id,omitempty"`
	WorkflowID       string     `json:"workflow_id"`
	TriggerTopic     string     `json:"trigger_topic,omitempty"`
	TriggerEventID   string     `json:"trigger_event_id,omitempty"`
	Status           Status     `json:"status"`
	PayloadJSON      string     `json:"payload_json"`
	StateJSON        string     `json:"state_json"`
	CurrentStepIndex int        `json:"current_step_index"`
	CurrentStepID    string     `json:"current_step_id,omitempty"`
	Attempts         int        `json:"attempts"`
	NextRunAt        time.Time  `json:"next_run_at"`
	LeaseOwner       string     `json:"lease_owner,omitempty"`
	LeaseToken       string     `json:"-"`
	LeaseUntil       *time.Time `json:"lease_until,omitempty"`
	LastError        string     `json:"last_error,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
}

// StepExecution records the durable outcome of a single step within a Run.
type StepExecution struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"tenant_id,omitempty"`
	RunID      string     `json:"run_id"`
	StepIndex  int        `json:"step_index"`
	StepID     string     `json:"step_id"`
	Action     string     `json:"action"`
	Status     Status     `json:"status"`
	Attempt    int        `json:"attempt"`
	OutputJSON string     `json:"output_json"`
	LastError  string     `json:"last_error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// ListRunsFilter bounds run listing queries.
type ListRunsFilter struct {
	WorkflowID string
	Status     Status
	Limit      int
}

// Store persists durable workflow runs and step executions.
type Store interface {
	CreateRun(ctx context.Context, run Run) (Run, bool, error)
	GetRun(ctx context.Context, id string) (Run, error)
	ListRuns(ctx context.Context, filter ListRunsFilter) ([]Run, error)
	ListSteps(ctx context.Context, runID string) ([]StepExecution, error)
	ClaimDueRun(ctx context.Context, workerID string, now time.Time, leaseDuration time.Duration) (Run, string, bool, error)
	UpsertStep(ctx context.Context, step StepExecution) error
	CheckpointRun(ctx context.Context, runID, leaseOwner, leaseToken string, status Status, stepIndex int, stepID, stateJSON string, nextRunAt time.Time, attempts int, lastError string, completedAt *time.Time) error
	ReplayRun(ctx context.Context, runID string, now time.Time) (Run, error)
}
