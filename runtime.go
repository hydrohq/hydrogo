package hydrogo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// Record represents a collection record exposed to extension handlers and jobs.
type Record struct {
	ID         string         `json:"id"`
	Collection string         `json:"collection"`
	Data       map[string]any `json:"data"`
	Version    int            `json:"version"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

// RecordStore provides tenant-scoped CRUD access to dynamic YAML collections.
type RecordStore interface {
	Get(ctx context.Context, collection, id string) (Record, error)
	Create(ctx context.Context, collection string, data map[string]any) (Record, error)
	Update(ctx context.Context, collection, id string, data map[string]any) (Record, error)
	Delete(ctx context.Context, collection, id string) error
}

// ErrWorkflowsDisabled is returned by Runtime.TriggerWorkflow when the
// durable workflows module is not active.
var ErrWorkflowsDisabled = errors.New("workflows module is not enabled")

// ErrRealtimeDisabled is returned by Runtime.Publish when the realtime hub
// module is not active.
var ErrRealtimeDisabled = errors.New("realtime module is not enabled")

// ErrLedgerDisabled is returned by Runtime ledger operations when the opt-in
// ledger module is not active.
var ErrLedgerDisabled = errors.New("ledger module is not enabled")

// LedgerLineInput describes one debit or credit line passed via Runtime.PostJournal.
type LedgerLineInput struct {
	AccountID   string `json:"account_id"`
	DebitMinor  int64  `json:"debit_minor"`
	CreditMinor int64  `json:"credit_minor"`
	Memo        string `json:"memo,omitempty"`
}

// LedgerPostInput describes an atomic double-entry journal entry created from a Go extension.
type LedgerPostInput struct {
	PostedAt       time.Time         `json:"posted_at,omitempty"`
	Currency       string            `json:"currency,omitempty"`
	ReferenceType  string            `json:"reference_type,omitempty"`
	ReferenceID    string            `json:"reference_id,omitempty"`
	IdempotencyKey string            `json:"idempotency_key,omitempty"`
	Memo           string            `json:"memo"`
	CreatedBy      string            `json:"created_by,omitempty"`
	Lines          []LedgerLineInput `json:"lines"`
}

// LedgerJournal summarizes a posted or reversed journal entry returned by Runtime.
type LedgerJournal struct {
	ID            string    `json:"id"`
	PostedAt      time.Time `json:"posted_at"`
	ReferenceType string    `json:"reference_type,omitempty"`
	ReferenceID   string    `json:"reference_id,omitempty"`
	Memo          string    `json:"memo"`
	ReversedBy    string    `json:"reversed_by,omitempty"`
	ReversesID    string    `json:"reverses_id,omitempty"`
	CreatedBy     string    `json:"created_by,omitempty"`
}

// LedgerAccountBalance summarizes an account balance in integer minor units.
type LedgerAccountBalance struct {
	AccountID        string `json:"account_id"`
	Code             string `json:"code"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	Currency         string `json:"currency"`
	DebitTotalMinor  int64  `json:"debit_total_minor"`
	CreditTotalMinor int64  `json:"credit_total_minor"`
	BalanceMinor     int64  `json:"balance_minor"`
}

// LedgerService exposes atomic double-entry posting, immutable reversals, and
// balance lookup to extensions when the opt-in ledger module is enabled.
type LedgerService interface {
	PostJournal(ctx context.Context, in LedgerPostInput) (LedgerJournal, bool, error)
	ReverseJournal(ctx context.Context, journalID, actorID, reason string) (LedgerJournal, error)
	GetBalance(ctx context.Context, accountID string) (LedgerAccountBalance, error)
}

// WorkflowTriggerer starts durable workflow runs on behalf of Runtime.
type WorkflowTriggerer interface {
	Trigger(ctx context.Context, workflowID string, payload map[string]any) (string, error)
}

// RealtimePublisher broadcasts structured events onto named realtime channels.
type RealtimePublisher interface {
	Publish(ctx context.Context, channel string, payload any) error
}

// WorkflowStepFunc executes a named Go workflow step (used directly or from
// declarative durable workflows).
type WorkflowStepFunc func(ctx context.Context, rt *Runtime, input map[string]any) (map[string]any, error)

// WorkflowAction registers a named Go workflow action handler on a.
func (a *App) WorkflowAction(name string, fn WorkflowStepFunc) error {
	if a == nil {
		return errors.New("app is required")
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || fn == nil {
		return errors.New("workflow action name and function are required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.workflowActions == nil {
		a.workflowActions = make(map[string]WorkflowStepFunc)
	}
	if _, exists := a.workflowActions[trimmed]; exists {
		return fmt.Errorf("duplicate workflow action %q", trimmed)
	}
	a.workflowActions[trimmed] = fn
	return nil
}

// WorkflowActionByName returns a registered WorkflowStepFunc by name.
func (a *App) WorkflowActionByName(name string) (WorkflowStepFunc, bool) {
	if a == nil {
		return nil, false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	fn, ok := a.workflowActions[strings.TrimSpace(name)]
	return fn, ok
}

// Runtime exposes host services (database, logger, collections store,
// durable workflows triggerer) to custom route handlers, cron jobs, and
// workflow steps.
type Runtime struct {
	db        *sql.DB
	logger    *slog.Logger
	records   RecordStore
	workflows WorkflowTriggerer
	realtime  RealtimePublisher
	ledger    LedgerService
}

// NewRuntime constructs a Runtime from host dependencies.
func NewRuntime(db *sql.DB, logger *slog.Logger, records RecordStore) *Runtime {
	return &Runtime{db: db, logger: logger, records: records}
}

// WithWorkflows attaches a WorkflowTriggerer to r and returns r for chaining.
func (r *Runtime) WithWorkflows(t WorkflowTriggerer) *Runtime {
	if r != nil {
		r.workflows = t
	}
	return r
}

// WithRealtime attaches a RealtimePublisher to r and returns r for chaining.
func (r *Runtime) WithRealtime(pub RealtimePublisher) *Runtime {
	if r != nil {
		r.realtime = pub
	}
	return r
}

// WithLedger attaches a LedgerService to r and returns r for chaining.
func (r *Runtime) WithLedger(l LedgerService) *Runtime {
	if r != nil {
		r.ledger = l
	}
	return r
}

// Ledger returns the attached LedgerService, or nil if the ledger module is off.
func (r *Runtime) Ledger() LedgerService {
	if r == nil {
		return nil
	}
	return r.ledger
}

// PostJournal posts an atomic balanced journal entry via the active ledger module.
func (r *Runtime) PostJournal(ctx context.Context, in LedgerPostInput) (LedgerJournal, bool, error) {
	if r == nil || r.ledger == nil {
		return LedgerJournal{}, false, ErrLedgerDisabled
	}
	return r.ledger.PostJournal(ctx, in)
}

// ReverseJournal posts an immutable offsetting reversal journal for journalID.
func (r *Runtime) ReverseJournal(ctx context.Context, journalID, actorID, reason string) (LedgerJournal, error) {
	if r == nil || r.ledger == nil {
		return LedgerJournal{}, ErrLedgerDisabled
	}
	return r.ledger.ReverseJournal(ctx, journalID, actorID, reason)
}

// Publish emits payload onto a realtime channel (e.g. "public:alerts",
// "member:m_1", "staff:commerce"). Returns ErrRealtimeDisabled when realtime is off.
func (r *Runtime) Publish(ctx context.Context, channel string, payload any) error {
	if r == nil || r.realtime == nil {
		return ErrRealtimeDisabled
	}
	ch := strings.TrimSpace(channel)
	if ch == "" {
		return errors.New("realtime channel is required")
	}
	return r.realtime.Publish(ctx, ch, payload)
}

// TriggerWorkflow enqueues a durable workflow run by workflowID with payload
// and returns the created run ID.
func (r *Runtime) TriggerWorkflow(ctx context.Context, workflowID string, payload map[string]any) (string, error) {
	if r == nil || r.workflows == nil {
		return "", ErrWorkflowsDisabled
	}
	id := strings.TrimSpace(workflowID)
	if id == "" {
		return "", errors.New("workflow id is required")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	return r.workflows.Trigger(ctx, id, payload)
}

// DB returns the underlying database handle (nil if not initialized).
func (r *Runtime) DB() *sql.DB {
	if r == nil {
		return nil
	}
	return r.db
}

// Logger returns the server structured logger (falling back to slog.Default()).
func (r *Runtime) Logger() *slog.Logger {
	if r == nil || r.logger == nil {
		return slog.Default()
	}
	return r.logger
}

// Records returns the tenant-scoped RecordStore for querying or mutating
// collection records (nil if the collections module is inactive).
func (r *Runtime) Records() RecordStore {
	if r == nil {
		return nil
	}
	return r.records
}

type runtimeContextKey struct{}

// WithRuntimeContext attaches rt to ctx.
func WithRuntimeContext(ctx context.Context, rt *Runtime) context.Context {
	return context.WithValue(ctx, runtimeContextKey{}, rt)
}

// RuntimeFromContext extracts the *Runtime attached to a request or job context.
func RuntimeFromContext(ctx context.Context) (*Runtime, bool) {
	if ctx == nil {
		return nil, false
	}
	rt, ok := ctx.Value(runtimeContextKey{}).(*Runtime)
	return rt, ok && rt != nil
}
