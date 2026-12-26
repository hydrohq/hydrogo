package sqlstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

const sqliteTimeLayout = "2006-01-02T15:04:05.000000000Z"

// Store persists durable workflow runs and steps for SQLite, PostgreSQL, and MySQL.
type Store struct {
	DB                 *sql.DB
	Dialect            database.Dialect
	RequireTenantScope bool
}

func (s Store) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s Store) dbTime(t time.Time) any {
	utc := t.UTC()
	if s.Dialect == database.SQLite {
		return utc.Format(sqliteTimeLayout)
	}
	return utc
}

func (s Store) nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return s.dbTime(*t)
}

func (s Store) tenantID(ctx context.Context) (string, error) {
	if s.RequireTenantScope {
		scope, err := tenant.Require(ctx)
		if err != nil {
			return "", err
		}
		return scope.TenantID, nil
	}
	if scope, err := tenant.FromContext(ctx); err == nil {
		return scope.TenantID, nil
	}
	return "", nil
}

func (s Store) within(ctx context.Context, fn func(database.Executor) error) error {
	if s.DB == nil {
		return errors.New("workflow database is not configured")
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, fn)
}

func (s Store) withinQuery(ctx context.Context, fn func(database.QueryExecutor) error) error {
	if s.DB == nil {
		return errors.New("workflow database is not configured")
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, fn)
}

func (s Store) CreateRun(ctx context.Context, run workflows.Run) (workflows.Run, bool, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.Run{}, false, err
	}
	run.TenantID = tenantID
	var trigEvent sql.NullString
	if strings.TrimSpace(run.TriggerEventID) != "" {
		trigEvent = sql.NullString{String: strings.TrimSpace(run.TriggerEventID), Valid: true}
	}

	err = s.within(ctx, func(exec database.Executor) error {
		q := `INSERT INTO workflow_runs (id, tenant_id, workflow_id, trigger_topic, trigger_event_id, status, payload_json, state_json, current_step_index, current_step_id, attempts, next_run_at, created_at, updated_at) VALUES (` +
			s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `,` + s.p(10) + `,` + s.p(11) + `,` + s.p(12) + `,` + s.p(13) + `,` + s.p(14) + `)`
		_, insertErr := exec.ExecContext(ctx, q,
			run.ID, run.TenantID, run.WorkflowID, run.TriggerTopic, trigEvent, string(run.Status),
			run.PayloadJSON, run.StateJSON, run.CurrentStepIndex, run.CurrentStepID, run.Attempts,
			s.dbTime(run.NextRunAt), s.dbTime(run.CreatedAt), s.dbTime(run.UpdatedAt))
		return insertErr
	})
	if err != nil {
		if trigEvent.Valid && database.IsUniqueViolation(err) {
			existing, lookupErr := s.getRunByTriggerEvent(ctx, tenantID, run.WorkflowID, trigEvent.String)
			if lookupErr == nil {
				return existing, false, nil
			}
		}
		return workflows.Run{}, false, err
	}
	return run, true, nil
}

func (s Store) getRunByTriggerEvent(ctx context.Context, tenantID, workflowID, eventID string) (workflows.Run, error) {
	var run workflows.Run
	err := s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT id, tenant_id, workflow_id, trigger_topic, COALESCE(trigger_event_id,''), status, payload_json, state_json, current_step_index, current_step_id, attempts, next_run_at, COALESCE(lease_owner,''), COALESCE(lease_token,''), lease_until, COALESCE(last_error,''), created_at, updated_at, completed_at
			FROM workflow_runs WHERE tenant_id = ` + s.p(1) + ` AND workflow_id = ` + s.p(2) + ` AND trigger_event_id = ` + s.p(3) + ` LIMIT 1`
		return scanRun(qExec.QueryRowContext(ctx, q, tenantID, workflowID, eventID), &run)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return workflows.Run{}, workflows.ErrRunNotFound
	}
	return run, err
}

func (s Store) GetRun(ctx context.Context, id string) (workflows.Run, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.Run{}, err
	}
	var run workflows.Run
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT id, tenant_id, workflow_id, trigger_topic, COALESCE(trigger_event_id,''), status, payload_json, state_json, current_step_index, current_step_id, attempts, next_run_at, COALESCE(lease_owner,''), COALESCE(lease_token,''), lease_until, COALESCE(last_error,''), created_at, updated_at, completed_at
			FROM workflow_runs WHERE id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2)
		return scanRun(qExec.QueryRowContext(ctx, q, id, tenantID), &run)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return workflows.Run{}, workflows.ErrRunNotFound
	}
	return run, err
}

func (s Store) ListRuns(ctx context.Context, filter workflows.ListRunsFilter) ([]workflows.Run, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var runs []workflows.Run
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		args := []any{tenantID}
		where := `tenant_id = ` + s.p(1)
		idx := 2
		if strings.TrimSpace(filter.WorkflowID) != "" {
			where += ` AND workflow_id = ` + s.p(idx)
			args = append(args, strings.TrimSpace(filter.WorkflowID))
			idx++
		}
		if filter.Status != "" {
			where += ` AND status = ` + s.p(idx)
			args = append(args, string(filter.Status))
			idx++
		}
		args = append(args, limit)
		q := `SELECT id, tenant_id, workflow_id, trigger_topic, COALESCE(trigger_event_id,''), status, payload_json, state_json, current_step_index, current_step_id, attempts, next_run_at, COALESCE(lease_owner,''), COALESCE(lease_token,''), lease_until, COALESCE(last_error,''), created_at, updated_at, completed_at
			FROM workflow_runs WHERE ` + where + ` ORDER BY created_at DESC, id DESC LIMIT ` + s.p(idx)
		rows, err := qExec.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r workflows.Run
			if err := scanRun(rows, &r); err != nil {
				return err
			}
			runs = append(runs, r)
		}
		return rows.Err()
	})
	return runs, err
}

func (s Store) ListSteps(ctx context.Context, runID string) ([]workflows.StepExecution, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	var steps []workflows.StepExecution
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT id, tenant_id, run_id, step_index, step_id, action, status, attempt, output_json, COALESCE(last_error,''), started_at, finished_at
			FROM workflow_steps WHERE run_id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2) + ` ORDER BY step_index ASC`
		rows, err := qExec.QueryContext(ctx, q, runID, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var st workflows.StepExecution
			var statusRaw string
			var started, finished any
			if err := rows.Scan(&st.ID, &st.TenantID, &st.RunID, &st.StepIndex, &st.StepID, &st.Action, &statusRaw, &st.Attempt, &st.OutputJSON, &st.LastError, &started, &finished); err != nil {
				return err
			}
			st.Status = workflows.Status(statusRaw)
			if st.StartedAt, err = parseDBTime(started); err != nil {
				return err
			}
			if st.FinishedAt, err = parseNullableDBTime(finished); err != nil {
				return err
			}
			steps = append(steps, st)
		}
		return rows.Err()
	})
	return steps, err
}

func (s Store) ClaimDueRun(ctx context.Context, workerID string, now time.Time, leaseDuration time.Duration) (workflows.Run, string, bool, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.Run{}, "", false, err
	}
	var (
		claimed workflows.Run
		token   string
		ok      bool
	)
	nowVal := s.dbTime(now)
	untilVal := s.dbTime(now.Add(leaseDuration))

	err = s.within(ctx, func(exec database.Executor) error {
		qSelect := `SELECT id, tenant_id, workflow_id, trigger_topic, COALESCE(trigger_event_id,''), status, payload_json, state_json, current_step_index, current_step_id, attempts, next_run_at, COALESCE(lease_owner,''), COALESCE(lease_token,''), lease_until, COALESCE(last_error,''), created_at, updated_at, completed_at
			FROM workflow_runs
			WHERE tenant_id = ` + s.p(1) + ` AND ((status IN ('pending','waiting') AND next_run_at <= ` + s.p(2) + `) OR (status = 'running' AND lease_until <= ` + s.p(3) + `))
			ORDER BY next_run_at ASC, created_at ASC, id ASC LIMIT 1`
		row := exec.(database.QueryExecutor).QueryRowContext(ctx, qSelect, tenantID, nowVal, nowVal)
		if scanErr := scanRun(row, &claimed); scanErr != nil {
			if errors.Is(scanErr, sql.ErrNoRows) {
				return nil
			}
			return scanErr
		}
		token = newLeaseToken()
		qUpdate := `UPDATE workflow_runs
			SET status = 'running', lease_owner = ` + s.p(1) + `, lease_token = ` + s.p(2) + `, lease_until = ` + s.p(3) + `, updated_at = ` + s.p(4) + `
			WHERE id = ` + s.p(5) + ` AND tenant_id = ` + s.p(6) + ` AND ((status IN ('pending','waiting') AND next_run_at <= ` + s.p(7) + `) OR (status = 'running' AND lease_until <= ` + s.p(8) + `))`
		res, updErr := exec.ExecContext(ctx, qUpdate, workerID, token, untilVal, nowVal, claimed.ID, tenantID, nowVal, nowVal)
		if updErr != nil {
			return updErr
		}
		affected, affErr := res.RowsAffected()
		if affErr != nil {
			return affErr
		}
		if affected == 1 {
			claimed.Status = workflows.StatusRunning
			claimed.LeaseOwner = workerID
			claimed.LeaseToken = token
			ok = true
		}
		return nil
	})
	return claimed, token, ok, err
}

func (s Store) UpsertStep(ctx context.Context, step workflows.StepExecution) error {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return err
	}
	step.TenantID = tenantID
	return s.within(ctx, func(exec database.Executor) error {
		qUpdate := `UPDATE workflow_steps SET action = ` + s.p(1) + `, status = ` + s.p(2) + `, attempt = ` + s.p(3) + `, output_json = ` + s.p(4) + `, last_error = ` + s.p(5) + `, started_at = ` + s.p(6) + `, finished_at = ` + s.p(7) + `
			WHERE run_id = ` + s.p(8) + ` AND step_id = ` + s.p(9) + ` AND tenant_id = ` + s.p(10)
		res, err := exec.ExecContext(ctx, qUpdate, step.Action, string(step.Status), step.Attempt, step.OutputJSON, step.LastError, s.dbTime(step.StartedAt), s.nullableTime(step.FinishedAt), step.RunID, step.StepID, tenantID)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if rows > 0 {
			return nil
		}
		qInsert := `INSERT INTO workflow_steps (id, tenant_id, run_id, step_index, step_id, action, status, attempt, output_json, last_error, started_at, finished_at) VALUES (` +
			s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `,` + s.p(10) + `,` + s.p(11) + `,` + s.p(12) + `)`
		_, err = exec.ExecContext(ctx, qInsert, step.ID, tenantID, step.RunID, step.StepIndex, step.StepID, step.Action, string(step.Status), step.Attempt, step.OutputJSON, step.LastError, s.dbTime(step.StartedAt), s.nullableTime(step.FinishedAt))
		return err
	})
}

// AdvanceStep durably checkpoints intermediate step progress while keeping the
// caller's active lease intact so restarts or lease expiry skip completed steps.
func (s Store) AdvanceStep(ctx context.Context, runID, leaseOwner, leaseToken string, stepIndex int, stepID, stateJSON string) error {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return err
	}
	return s.within(ctx, func(exec database.Executor) error {
		q := `UPDATE workflow_runs
			SET current_step_index = ` + s.p(1) + `, current_step_id = ` + s.p(2) + `, state_json = ` + s.p(3) + `, attempts = 0, updated_at = ` + s.p(4) + `
			WHERE id = ` + s.p(5) + ` AND tenant_id = ` + s.p(6) + ` AND lease_owner = ` + s.p(7) + ` AND lease_token = ` + s.p(8)
		res, err := exec.ExecContext(ctx, q, stepIndex, stepID, stateJSON, s.dbTime(time.Now().UTC()), runID, tenantID, leaseOwner, leaseToken)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if rows != 1 {
			return workflows.ErrLeaseLost
		}
		return nil
	})
}

func (s Store) CheckpointRun(ctx context.Context, runID, leaseOwner, leaseToken string, status workflows.Status, stepIndex int, stepID, stateJSON string, nextRunAt time.Time, attempts int, lastError string, completedAt *time.Time) error {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return err
	}
	return s.within(ctx, func(exec database.Executor) error {
		q := `UPDATE workflow_runs
			SET status = ` + s.p(1) + `, current_step_index = ` + s.p(2) + `, current_step_id = ` + s.p(3) + `, state_json = ` + s.p(4) + `, next_run_at = ` + s.p(5) + `, attempts = ` + s.p(6) + `, last_error = ` + s.p(7) + `, lease_owner = NULL, lease_token = NULL, lease_until = NULL, updated_at = ` + s.p(8) + `, completed_at = ` + s.p(9) + `
			WHERE id = ` + s.p(10) + ` AND tenant_id = ` + s.p(11) + ` AND lease_owner = ` + s.p(12) + ` AND lease_token = ` + s.p(13)
		res, err := exec.ExecContext(ctx, q, string(status), stepIndex, stepID, stateJSON, s.dbTime(nextRunAt), attempts, lastError, s.dbTime(time.Now().UTC()), s.nullableTime(completedAt), runID, tenantID, leaseOwner, leaseToken)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if rows != 1 {
			return workflows.ErrLeaseLost
		}
		return nil
	})
}

func (s Store) ReplayRun(ctx context.Context, runID string, now time.Time) (workflows.Run, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.Run{}, err
	}
	nowVal := s.dbTime(now)
	var updated bool
	err = s.within(ctx, func(exec database.Executor) error {
		q := `UPDATE workflow_runs
			SET status = 'pending', attempts = 0, last_error = '', next_run_at = ` + s.p(1) + `, lease_owner = NULL, lease_token = NULL, lease_until = NULL, updated_at = ` + s.p(2) + `, completed_at = NULL
			WHERE id = ` + s.p(3) + ` AND tenant_id = ` + s.p(4) + ` AND status = 'failed'`
		res, err := exec.ExecContext(ctx, q, nowVal, nowVal, runID, tenantID)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		updated = rows == 1
		return nil
	})
	if err != nil {
		return workflows.Run{}, err
	}
	if !updated {
		existing, getErr := s.GetRun(ctx, runID)
		if getErr != nil {
			return workflows.Run{}, getErr
		}
		return workflows.Run{}, fmt.Errorf("%w (status=%s)", workflows.ErrRunNotReplayable, existing.Status)
	}
	return s.GetRun(ctx, runID)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRun(scanner rowScanner, out *workflows.Run) error {
	var statusRaw string
	var nextRun, leaseUntil, created, updated, completed any
	if err := scanner.Scan(
		&out.ID, &out.TenantID, &out.WorkflowID, &out.TriggerTopic, &out.TriggerEventID,
		&statusRaw, &out.PayloadJSON, &out.StateJSON, &out.CurrentStepIndex, &out.CurrentStepID,
		&out.Attempts, &nextRun, &out.LeaseOwner, &out.LeaseToken, &leaseUntil, &out.LastError,
		&created, &updated, &completed,
	); err != nil {
		return err
	}
	out.Status = workflows.Status(statusRaw)
	var err error
	if out.NextRunAt, err = parseDBTime(nextRun); err != nil {
		return err
	}
	if out.LeaseUntil, err = parseNullableDBTime(leaseUntil); err != nil {
		return err
	}
	if out.CreatedAt, err = parseDBTime(created); err != nil {
		return err
	}
	if out.UpdatedAt, err = parseDBTime(updated); err != nil {
		return err
	}
	if out.CompletedAt, err = parseNullableDBTime(completed); err != nil {
		return err
	}
	return nil
}

func parseDBTime(v any) (time.Time, error) {
	switch typed := v.(type) {
	case time.Time:
		return typed.UTC(), nil
	case string:
		return time.Parse(time.RFC3339Nano, typed)
	case []byte:
		return time.Parse(time.RFC3339Nano, string(typed))
	default:
		return time.Time{}, fmt.Errorf("unsupported workflow time type %T", v)
	}
}

func parseNullableDBTime(v any) (*time.Time, error) {
	if v == nil {
		return nil, nil
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return nil, nil
	}
	t, err := parseDBTime(v)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func newLeaseToken() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
