package workflows

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

type Status string

const (
	StatusPending         Status = "pending"
	StatusRunning         Status = "running"
	StatusWaiting         Status = "waiting"
	StatusWaitingApproval Status = "waiting_approval"
	StatusSkipped         Status = "skipped"
	StatusCompleted       Status = "completed"
	StatusFailed          Status = "failed"
	StatusCancelled       Status = "cancelled"
)

type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalRejected ApprovalStatus = "rejected"
	ApprovalExpired  ApprovalStatus = "expired"
)

const (
	ApprovalDecisionApprove = "approve"
	ApprovalDecisionReject  = "reject"
)

var (
	ErrRunNotFound             = errors.New("workflow run not found")
	ErrRunNotReplayable        = errors.New("only failed workflow runs can be replayed")
	ErrLeaseLost               = errors.New("workflow run lease lost")
	ErrApprovalNotFound        = errors.New("workflow approval not found")
	ErrApprovalNotPending      = errors.New("workflow approval is no longer pending")
	ErrApprovalForbidden       = errors.New("you are not authorized to decide this approval")
	ErrApprovalCommentRequired = errors.New("comment is required when rejecting this approval")
	ErrApprovalVersionConflict = errors.New("workflow approval version conflict")
	ErrApprovalAlreadyDecided  = errors.New("you have already submitted a decision for this approval")
	ErrIdempotencyConflict     = errors.New("idempotency key already used for a different approval action")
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

// ApproverPrincipal describes an authenticated staff user acting on an approval.
type ApproverPrincipal struct {
	UserID      string
	Role        string
	Permissions map[string]bool
	IsAdmin     bool
}

// Approval represents one durable human-in-the-loop gate inside a workflow run.
type Approval struct {
	ID                     string             `json:"id"`
	TenantID               string             `json:"tenant_id,omitempty"`
	RunID                  string             `json:"run_id"`
	WorkflowID             string             `json:"workflow_id"`
	StepIndex              int                `json:"step_index"`
	StepID                 string             `json:"step_id"`
	Title                  string             `json:"title"`
	Summary                map[string]any     `json:"summary,omitempty"`
	ApproverRoles          []string           `json:"approver_roles,omitempty"`
	ApproverPermissions    []string           `json:"approver_permissions,omitempty"`
	ApproverUsers          []string           `json:"approver_users,omitempty"`
	MinApprovals           int                `json:"min_approvals"`
	ApprovedCount          int                `json:"approved_count"`
	Status                 ApprovalStatus     `json:"status"`
	RequireCommentOnReject bool               `json:"require_comment_on_reject"`
	OnTimeout              string             `json:"on_timeout,omitempty"`
	EscalateRoles          []string           `json:"escalate_roles,omitempty"`
	DecidedBy              string             `json:"decided_by,omitempty"`
	DecidedAt              *time.Time         `json:"decided_at,omitempty"`
	Comment                string             `json:"comment,omitempty"`
	ExpiresAt              *time.Time         `json:"expires_at,omitempty"`
	Version                int                `json:"version"`
	CreatedAt              time.Time          `json:"created_at"`
	UpdatedAt              time.Time          `json:"updated_at"`
	Decisions              []ApprovalDecision `json:"decisions,omitempty"`
}

// HasApproverSelectors reports whether at least one approver matcher is configured.
func (a Approval) HasApproverSelectors() bool {
	return len(a.ApproverRoles) > 0 || len(a.ApproverPermissions) > 0 || len(a.ApproverUsers) > 0
}

// AllowsPrincipal checks fail-closed whether p is eligible to view/decide this approval.
func (a Approval) AllowsPrincipal(p ApproverPrincipal) bool {
	userID := strings.TrimSpace(p.UserID)
	if userID == "" || !a.HasApproverSelectors() {
		return false
	}
	for _, allowedUser := range a.ApproverUsers {
		if strings.TrimSpace(allowedUser) == userID {
			return true
		}
	}
	role := strings.ToLower(strings.TrimSpace(p.Role))
	if role != "" {
		for _, allowedRole := range a.ApproverRoles {
			if strings.ToLower(strings.TrimSpace(allowedRole)) == role {
				return true
			}
		}
	}
	for _, perm := range a.ApproverPermissions {
		trimmed := strings.TrimSpace(perm)
		if trimmed == "" {
			continue
		}
		if p.Permissions != nil && p.Permissions[trimmed] {
			return true
		}
	}
	return false
}

// ApprovalDecision records one approver's vote on an Approval.
type ApprovalDecision struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"tenant_id,omitempty"`
	ApprovalID     string    `json:"approval_id"`
	UserID         string    `json:"user_id"`
	Decision       string    `json:"decision"`
	Comment        string    `json:"comment,omitempty"`
	IdempotencyKey string    `json:"idempotency_key,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// ListApprovalsFilter bounds approval queries.
type ListApprovalsFilter struct {
	Status     ApprovalStatus
	WorkflowID string
	RunID      string
	Limit      int
	Offset     int
}

// RecordDecisionParams carries validated decision inputs to ApprovalStore.
type RecordDecisionParams struct {
	ApprovalID       string
	Principal        ApproverPrincipal
	Decision         string
	Comment          string
	ExpectedVersion  int
	IdempotencyKey   string
	NextStepIndex    int
	HasNextStepIndex bool
	NextStepID       string
	Now              time.Time
}

// ApprovalTimeoutResult describes one approval affected by ExpireDueApprovals.
type ApprovalTimeoutResult struct {
	Approval  Approval
	Run       *Run
	Escalated bool
	Expired   bool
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

// ApprovalStore persists human-in-the-loop workflow approvals and resumes runs atomically.
type ApprovalStore interface {
	CreateOrGetApproval(ctx context.Context, approval Approval) (Approval, bool, error)
	GetApproval(ctx context.Context, id string) (Approval, error)
	ListApprovals(ctx context.Context, filter ListApprovalsFilter) ([]Approval, error)
	RecordApprovalDecision(ctx context.Context, params RecordDecisionParams) (Approval, ApprovalDecision, Run, bool, error)
	ExpireDueApprovals(ctx context.Context, now time.Time) ([]ApprovalTimeoutResult, error)
}

func cloneStrings(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	out := make([]string, 0, len(src))
	for _, s := range src {
		trimmed := strings.TrimSpace(s)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}
