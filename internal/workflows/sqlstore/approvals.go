package sqlstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

func (s Store) dbBool(v bool) any {
	if s.Dialect == database.Postgres {
		return v
	}
	if v {
		return 1
	}
	return 0
}

func (s Store) CreateOrGetApproval(ctx context.Context, approval workflows.Approval) (workflows.Approval, bool, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.Approval{}, false, err
	}
	approval.TenantID = tenantID
	if approval.MinApprovals < 1 {
		approval.MinApprovals = 1
	}
	if approval.Version < 1 {
		approval.Version = 1
	}
	if approval.Status == "" {
		approval.Status = workflows.ApprovalPending
	}

	err = s.within(ctx, func(exec database.Executor) error {
		q := `INSERT INTO workflow_approvals
			(id, tenant_id, run_id, workflow_id, step_index, step_id, title, summary_json,
			 approver_roles_json, approver_permissions_json, approver_users_json,
			 min_approvals, approved_count, status, require_comment_on_reject,
			 on_timeout, escalate_roles_json, decided_by, decided_at, comment, expires_at,
			 version, created_at, updated_at)
			VALUES (` +
			s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` +
			s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `,` + s.p(10) + `,` + s.p(11) + `,` + s.p(12) + `,` +
			s.p(13) + `,` + s.p(14) + `,` + s.p(15) + `,` + s.p(16) + `,` + s.p(17) + `,` + s.p(18) + `,` +
			s.p(19) + `,` + s.p(20) + `,` + s.p(21) + `,` + s.p(22) + `,` + s.p(23) + `,` + s.p(24) + `)`
		_, insertErr := exec.ExecContext(ctx, q,
			approval.ID,
			tenantID,
			approval.RunID,
			approval.WorkflowID,
			approval.StepIndex,
			approval.StepID,
			approval.Title,
			marshalJSONValue(approval.Summary, "{}"),
			marshalStringSlice(approval.ApproverRoles),
			marshalStringSlice(approval.ApproverPermissions),
			marshalStringSlice(approval.ApproverUsers),
			approval.MinApprovals,
			approval.ApprovedCount,
			string(approval.Status),
			s.dbBool(approval.RequireCommentOnReject),
			approval.OnTimeout,
			marshalStringSlice(approval.EscalateRoles),
			approval.DecidedBy,
			s.nullableTime(approval.DecidedAt),
			approval.Comment,
			s.nullableTime(approval.ExpiresAt),
			approval.Version,
			s.dbTime(approval.CreatedAt),
			s.dbTime(approval.UpdatedAt),
		)
		return insertErr
	})
	if err != nil {
		if database.IsUniqueViolation(err) {
			existing, lookupErr := s.getApprovalByRunStep(ctx, tenantID, approval.RunID, approval.StepID)
			if lookupErr == nil {
				return existing, false, nil
			}
		}
		return workflows.Approval{}, false, err
	}
	return approval, true, nil
}

func (s Store) getApprovalByRunStep(ctx context.Context, tenantID, runID, stepID string) (workflows.Approval, error) {
	var approval workflows.Approval
	err := s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT id, tenant_id, run_id, workflow_id, step_index, step_id, title, summary_json,
			approver_roles_json, approver_permissions_json, approver_users_json,
			min_approvals, approved_count, status, require_comment_on_reject,
			on_timeout, escalate_roles_json, decided_by, decided_at, comment, expires_at,
			version, created_at, updated_at
			FROM workflow_approvals WHERE tenant_id = ` + s.p(1) + ` AND run_id = ` + s.p(2) + ` AND step_id = ` + s.p(3) + ` LIMIT 1`
		return scanApproval(qExec.QueryRowContext(ctx, q, tenantID, runID, stepID), &approval)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return workflows.Approval{}, workflows.ErrApprovalNotFound
	}
	return approval, err
}

func (s Store) GetApproval(ctx context.Context, id string) (workflows.Approval, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.Approval{}, err
	}
	var approval workflows.Approval
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		var loadErr error
		approval, loadErr = s.loadApprovalTx(ctx, qExec, tenantID, id, true)
		return loadErr
	})
	return approval, err
}

func (s Store) ListApprovals(ctx context.Context, filter workflows.ListApprovalsFilter) ([]workflows.Approval, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var items []workflows.Approval
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		args := []any{tenantID}
		where := `tenant_id = ` + s.p(1)
		idx := 2
		if filter.Status != "" {
			where += ` AND status = ` + s.p(idx)
			args = append(args, string(filter.Status))
			idx++
		}
		if strings.TrimSpace(filter.WorkflowID) != "" {
			where += ` AND workflow_id = ` + s.p(idx)
			args = append(args, strings.TrimSpace(filter.WorkflowID))
			idx++
		}
		if strings.TrimSpace(filter.RunID) != "" {
			where += ` AND run_id = ` + s.p(idx)
			args = append(args, strings.TrimSpace(filter.RunID))
			idx++
		}
		offset := filter.Offset
		if offset < 0 {
			offset = 0
		}
		args = append(args, limit, offset)
		q := `SELECT id, tenant_id, run_id, workflow_id, step_index, step_id, title, summary_json,
			approver_roles_json, approver_permissions_json, approver_users_json,
			min_approvals, approved_count, status, require_comment_on_reject,
			on_timeout, escalate_roles_json, decided_by, decided_at, comment, expires_at,
			version, created_at, updated_at
			FROM workflow_approvals WHERE ` + where + ` ORDER BY created_at DESC, id DESC LIMIT ` + s.p(idx) + ` OFFSET ` + s.p(idx+1)
		rows, err := qExec.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a workflows.Approval
			if err := scanApproval(rows, &a); err != nil {
				return err
			}
			items = append(items, a)
		}
		return rows.Err()
	})
	return items, err
}

func (s Store) RecordApprovalDecision(ctx context.Context, params workflows.RecordDecisionParams) (workflows.Approval, workflows.ApprovalDecision, workflows.Run, bool, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.Approval{}, workflows.ApprovalDecision{}, workflows.Run{}, false, err
	}
	now := params.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	idemKey := strings.TrimSpace(params.IdempotencyKey)
	trimmedComment := strings.TrimSpace(params.Comment)
	var (
		outApproval workflows.Approval
		outDecision workflows.ApprovalDecision
		outRun      workflows.Run
		recorded    bool
	)

	err = s.within(ctx, func(exec database.Executor) error {
		qExec := exec.(database.QueryExecutor)

		if idemKey != "" {
			existingDec, found, err := s.findDecisionByIdempotency(ctx, qExec, tenantID, idemKey)
			if err != nil {
				return err
			}
			if found {
				if existingDec.ApprovalID != params.ApprovalID || existingDec.UserID != params.Principal.UserID || existingDec.Decision != params.Decision {
					return workflows.ErrIdempotencyConflict
				}
				outApproval, err = s.loadApprovalTx(ctx, qExec, tenantID, params.ApprovalID, true)
				if err != nil {
					return err
				}
				outDecision = existingDec
				outRun, err = s.loadRunTx(ctx, qExec, tenantID, outApproval.RunID)
				return err
			}
		}

		approval, err := s.loadApprovalTx(ctx, qExec, tenantID, params.ApprovalID, false)
		if err != nil {
			return err
		}
		if !approval.AllowsPrincipal(params.Principal) {
			return workflows.ErrApprovalForbidden
		}
		if approval.Status != workflows.ApprovalPending {
			return workflows.ErrApprovalNotPending
		}
		if approval.ExpiresAt != nil && !now.Before(*approval.ExpiresAt) {
			return workflows.ErrApprovalNotPending
		}
		if params.ExpectedVersion > 0 && approval.Version != params.ExpectedVersion {
			return workflows.ErrApprovalVersionConflict
		}
		if params.Decision == workflows.ApprovalDecisionReject && approval.RequireCommentOnReject && trimmedComment == "" {
			return workflows.ErrApprovalCommentRequired
		}

		decID := newApprovalID("wfd_")
		var dbIdem sql.NullString
		if idemKey != "" {
			dbIdem = sql.NullString{String: idemKey, Valid: true}
		}
		qDecInsert := `INSERT INTO workflow_approval_decisions
			(id, tenant_id, approval_id, user_id, decision, comment, idempotency_key, created_at)
			VALUES (` + s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `)`
		if _, err := exec.ExecContext(ctx, qDecInsert, decID, tenantID, approval.ID, params.Principal.UserID, params.Decision, trimmedComment, dbIdem, s.dbTime(now)); err != nil {
			if database.IsUniqueViolation(err) {
				if idemKey != "" {
					if existingDec, found, lookupErr := s.findDecisionByIdempotency(ctx, qExec, tenantID, idemKey); lookupErr == nil && found {
						if existingDec.ApprovalID != params.ApprovalID || existingDec.UserID != params.Principal.UserID || existingDec.Decision != params.Decision {
							return workflows.ErrIdempotencyConflict
						}
						outApproval, lookupErr = s.loadApprovalTx(ctx, qExec, tenantID, params.ApprovalID, true)
						if lookupErr != nil {
							return lookupErr
						}
						outDecision = existingDec
						outRun, lookupErr = s.loadRunTx(ctx, qExec, tenantID, outApproval.RunID)
						return lookupErr
					}
				}
				return workflows.ErrApprovalAlreadyDecided
			}
			return err
		}

		run, err := s.loadRunTx(ctx, qExec, tenantID, approval.RunID)
		if err != nil {
			return err
		}

		nextStatus := approval.Status
		nextApprovedCount := approval.ApprovedCount
		decidedBy := approval.DecidedBy
		decidedAt := approval.DecidedAt
		approvalComment := approval.Comment
		shouldResumeRun := false
		shouldCancelRun := false

		if params.Decision == workflows.ApprovalDecisionReject {
			nextStatus = workflows.ApprovalRejected
			decidedBy = params.Principal.UserID
			decidedAt = &now
			approvalComment = trimmedComment
			shouldCancelRun = true
		} else {
			nextApprovedCount++
			if trimmedComment != "" {
				approvalComment = trimmedComment
			}
			if nextApprovedCount >= approval.MinApprovals {
				nextStatus = workflows.ApprovalApproved
				decidedBy = params.Principal.UserID
				decidedAt = &now
				shouldResumeRun = true
			}
		}

		qUpdApp := `UPDATE workflow_approvals
			SET approved_count = ` + s.p(1) + `, status = ` + s.p(2) + `, decided_by = ` + s.p(3) + `, decided_at = ` + s.p(4) + `,
				comment = ` + s.p(5) + `, version = version + 1, updated_at = ` + s.p(6) + `
			WHERE id = ` + s.p(7) + ` AND tenant_id = ` + s.p(8) + ` AND version = ` + s.p(9) + ` AND status = 'pending'`
		res, err := exec.ExecContext(ctx, qUpdApp, nextApprovedCount, string(nextStatus), decidedBy, s.nullableTime(decidedAt), approvalComment, s.dbTime(now), approval.ID, tenantID, approval.Version)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return workflows.ErrApprovalVersionConflict
		}

		stepOut := map[string]any{
			"approval_id":    approval.ID,
			"status":         string(nextStatus),
			"approved_count": nextApprovedCount,
			"decided_by":     decidedBy,
			"comment":        trimmedComment,
		}
		stepOutJSON := marshalJSONValue(stepOut, "{}")

		if shouldCancelRun {
			qStep := `UPDATE workflow_steps SET status = 'cancelled', output_json = ` + s.p(1) + `, last_error = ` + s.p(2) + `, finished_at = ` + s.p(3) + `
				WHERE tenant_id = ` + s.p(4) + ` AND run_id = ` + s.p(5) + ` AND step_id = ` + s.p(6)
			if _, err := exec.ExecContext(ctx, qStep, stepOutJSON, "approval rejected", s.dbTime(now), tenantID, run.ID, approval.StepID); err != nil {
				return err
			}
			qRun := `UPDATE workflow_runs
				SET status = 'cancelled', last_error = ` + s.p(1) + `, completed_at = ` + s.p(2) + `,
					lease_owner = NULL, lease_token = NULL, lease_until = NULL, updated_at = ` + s.p(3) + `
				WHERE id = ` + s.p(4) + ` AND tenant_id = ` + s.p(5)
			if _, err := exec.ExecContext(ctx, qRun, "approval rejected", s.dbTime(now), s.dbTime(now), run.ID, tenantID); err != nil {
				return err
			}
		} else if shouldResumeRun {
			stateMap := map[string]any{}
			if strings.TrimSpace(run.StateJSON) != "" {
				_ = json.Unmarshal([]byte(run.StateJSON), &stateMap)
			}
			if stateMap == nil {
				stateMap = map[string]any{}
			}
			stateMap[approval.StepID] = stepOut
			nextStateJSON := marshalJSONValue(stateMap, "{}")

			qStep := `UPDATE workflow_steps SET status = 'completed', output_json = ` + s.p(1) + `, finished_at = ` + s.p(2) + `
				WHERE tenant_id = ` + s.p(3) + ` AND run_id = ` + s.p(4) + ` AND step_id = ` + s.p(5)
			if _, err := exec.ExecContext(ctx, qStep, stepOutJSON, s.dbTime(now), tenantID, run.ID, approval.StepID); err != nil {
				return err
			}
			nextIdx := approval.StepIndex + 1
			if params.HasNextStepIndex {
				nextIdx = params.NextStepIndex
			}
			qRun := `UPDATE workflow_runs
				SET status = 'pending', current_step_index = ` + s.p(1) + `, current_step_id = ` + s.p(2) + `,
					state_json = ` + s.p(3) + `, next_run_at = ` + s.p(4) + `, attempts = 0, last_error = '',
					lease_owner = NULL, lease_token = NULL, lease_until = NULL, updated_at = ` + s.p(5) + `
				WHERE id = ` + s.p(6) + ` AND tenant_id = ` + s.p(7)
			if _, err := exec.ExecContext(ctx, qRun, nextIdx, params.NextStepID, nextStateJSON, s.dbTime(now), s.dbTime(now), run.ID, tenantID); err != nil {
				return err
			}
		}

		outApproval, err = s.loadApprovalTx(ctx, qExec, tenantID, approval.ID, true)
		if err != nil {
			return err
		}
		outRun, err = s.loadRunTx(ctx, qExec, tenantID, approval.RunID)
		if err != nil {
			return err
		}
		outDecision = workflows.ApprovalDecision{
			ID:             decID,
			TenantID:       tenantID,
			ApprovalID:     approval.ID,
			UserID:         params.Principal.UserID,
			Decision:       params.Decision,
			Comment:        trimmedComment,
			IdempotencyKey: idemKey,
			CreatedAt:      now,
		}
		recorded = true
		return nil
	})
	return outApproval, outDecision, outRun, recorded, err
}

func (s Store) ExpireDueApprovals(ctx context.Context, now time.Time) ([]workflows.ApprovalTimeoutResult, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	utcNow := now.UTC()
	var due []workflows.Approval
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT id, tenant_id, run_id, workflow_id, step_index, step_id, title, summary_json,
			approver_roles_json, approver_permissions_json, approver_users_json,
			min_approvals, approved_count, status, require_comment_on_reject,
			on_timeout, escalate_roles_json, decided_by, decided_at, comment, expires_at,
			version, created_at, updated_at
			FROM workflow_approvals
			WHERE tenant_id = ` + s.p(1) + ` AND status = 'pending' AND expires_at IS NOT NULL AND expires_at <= ` + s.p(2) + `
			ORDER BY expires_at ASC LIMIT 50`
		rows, err := qExec.QueryContext(ctx, q, tenantID, s.dbTime(utcNow))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a workflows.Approval
			if err := scanApproval(rows, &a); err != nil {
				return err
			}
			due = append(due, a)
		}
		return rows.Err()
	})
	if err != nil || len(due) == 0 {
		return nil, err
	}

	results := make([]workflows.ApprovalTimeoutResult, 0, len(due))
	for _, item := range due {
		var resItem workflows.ApprovalTimeoutResult
		applied := false
		txErr := s.within(ctx, func(exec database.Executor) error {
			qExec := exec.(database.QueryExecutor)
			if strings.EqualFold(item.OnTimeout, "escalate") && len(item.EscalateRoles) > 0 {
				qEsc := `UPDATE workflow_approvals
					SET approver_roles_json = ` + s.p(1) + `, expires_at = NULL, version = version + 1, updated_at = ` + s.p(2) + `
					WHERE id = ` + s.p(3) + ` AND tenant_id = ` + s.p(4) + ` AND status = 'pending' AND version = ` + s.p(5)
				res, err := exec.ExecContext(ctx, qEsc, marshalStringSlice(item.EscalateRoles), s.dbTime(utcNow), item.ID, tenantID, item.Version)
				if err != nil {
					return err
				}
				rows, _ := res.RowsAffected()
				if rows != 1 {
					return nil
				}
				updated, err := s.loadApprovalTx(ctx, qExec, tenantID, item.ID, false)
				if err != nil {
					return err
				}
				resItem = workflows.ApprovalTimeoutResult{Approval: updated, Escalated: true}
				applied = true
				return nil
			}

			qExp := `UPDATE workflow_approvals
				SET status = 'expired', decided_at = ` + s.p(1) + `, comment = 'approval timed out', version = version + 1, updated_at = ` + s.p(2) + `
				WHERE id = ` + s.p(3) + ` AND tenant_id = ` + s.p(4) + ` AND status = 'pending' AND version = ` + s.p(5)
			res, err := exec.ExecContext(ctx, qExp, s.dbTime(utcNow), s.dbTime(utcNow), item.ID, tenantID, item.Version)
			if err != nil {
				return err
			}
			rows, _ := res.RowsAffected()
			if rows != 1 {
				return nil
			}
			qStep := `UPDATE workflow_steps SET status = 'failed', last_error = 'approval expired', finished_at = ` + s.p(1) + `
				WHERE tenant_id = ` + s.p(2) + ` AND run_id = ` + s.p(3) + ` AND step_id = ` + s.p(4)
			if _, err := exec.ExecContext(ctx, qStep, s.dbTime(utcNow), tenantID, item.RunID, item.StepID); err != nil {
				return err
			}
			qRun := `UPDATE workflow_runs
				SET status = 'cancelled', last_error = 'approval expired', completed_at = ` + s.p(1) + `,
					lease_owner = NULL, lease_token = NULL, lease_until = NULL, updated_at = ` + s.p(2) + `
				WHERE id = ` + s.p(3) + ` AND tenant_id = ` + s.p(4)
			if _, err := exec.ExecContext(ctx, qRun, s.dbTime(utcNow), s.dbTime(utcNow), item.RunID, tenantID); err != nil {
				return err
			}
			updated, err := s.loadApprovalTx(ctx, qExec, tenantID, item.ID, false)
			if err != nil {
				return err
			}
			run, err := s.loadRunTx(ctx, qExec, tenantID, item.RunID)
			if err != nil {
				return err
			}
			resItem = workflows.ApprovalTimeoutResult{Approval: updated, Run: &run, Expired: true}
			applied = true
			return nil
		})
		if txErr != nil {
			return results, txErr
		}
		if applied {
			results = append(results, resItem)
		}
	}
	return results, nil
}

func (s Store) loadApprovalTx(ctx context.Context, qExec database.QueryExecutor, tenantID, id string, withDecisions bool) (workflows.Approval, error) {
	var approval workflows.Approval
	q := `SELECT id, tenant_id, run_id, workflow_id, step_index, step_id, title, summary_json,
		approver_roles_json, approver_permissions_json, approver_users_json,
		min_approvals, approved_count, status, require_comment_on_reject,
		on_timeout, escalate_roles_json, decided_by, decided_at, comment, expires_at,
		version, created_at, updated_at
		FROM workflow_approvals WHERE id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2)
	err := scanApproval(qExec.QueryRowContext(ctx, q, id, tenantID), &approval)
	if errors.Is(err, sql.ErrNoRows) {
		return workflows.Approval{}, workflows.ErrApprovalNotFound
	}
	if err != nil {
		return workflows.Approval{}, err
	}
	if !withDecisions {
		return approval, nil
	}
	qDec := `SELECT id, tenant_id, approval_id, user_id, decision, comment, COALESCE(idempotency_key,''), created_at
		FROM workflow_approval_decisions WHERE approval_id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2) + ` ORDER BY created_at ASC`
	rows, err := qExec.QueryContext(ctx, qDec, approval.ID, tenantID)
	if err != nil {
		return workflows.Approval{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var d workflows.ApprovalDecision
		var created any
		if err := rows.Scan(&d.ID, &d.TenantID, &d.ApprovalID, &d.UserID, &d.Decision, &d.Comment, &d.IdempotencyKey, &created); err != nil {
			return workflows.Approval{}, err
		}
		if d.CreatedAt, err = parseDBTime(created); err != nil {
			return workflows.Approval{}, err
		}
		approval.Decisions = append(approval.Decisions, d)
	}
	return approval, rows.Err()
}

func (s Store) loadRunTx(ctx context.Context, qExec database.QueryExecutor, tenantID, runID string) (workflows.Run, error) {
	var run workflows.Run
	q := `SELECT id, tenant_id, workflow_id, trigger_topic, COALESCE(trigger_event_id,''), status, payload_json, state_json, current_step_index, current_step_id, attempts, next_run_at, COALESCE(lease_owner,''), COALESCE(lease_token,''), lease_until, COALESCE(last_error,''), created_at, updated_at, completed_at
		FROM workflow_runs WHERE id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2)
	err := scanRun(qExec.QueryRowContext(ctx, q, runID, tenantID), &run)
	if errors.Is(err, sql.ErrNoRows) {
		return workflows.Run{}, workflows.ErrRunNotFound
	}
	return run, err
}

func (s Store) findDecisionByIdempotency(ctx context.Context, qExec database.QueryExecutor, tenantID, key string) (workflows.ApprovalDecision, bool, error) {
	var d workflows.ApprovalDecision
	var created any
	q := `SELECT id, tenant_id, approval_id, user_id, decision, comment, COALESCE(idempotency_key,''), created_at
		FROM workflow_approval_decisions WHERE tenant_id = ` + s.p(1) + ` AND idempotency_key = ` + s.p(2) + ` LIMIT 1`
	err := qExec.QueryRowContext(ctx, q, tenantID, key).Scan(&d.ID, &d.TenantID, &d.ApprovalID, &d.UserID, &d.Decision, &d.Comment, &d.IdempotencyKey, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return workflows.ApprovalDecision{}, false, nil
	}
	if err != nil {
		return workflows.ApprovalDecision{}, false, err
	}
	if d.CreatedAt, err = parseDBTime(created); err != nil {
		return workflows.ApprovalDecision{}, false, err
	}
	return d, true, nil
}

func scanApproval(scanner rowScanner, out *workflows.Approval) error {
	var (
		summaryRaw, rolesRaw, permsRaw, usersRaw, escalateRaw string
		statusRaw                                             string
		reqCommentRaw                                         any
		decidedAtRaw, expiresAtRaw, createdRaw, updatedRaw    any
	)
	if err := scanner.Scan(
		&out.ID, &out.TenantID, &out.RunID, &out.WorkflowID, &out.StepIndex, &out.StepID, &out.Title, &summaryRaw,
		&rolesRaw, &permsRaw, &usersRaw,
		&out.MinApprovals, &out.ApprovedCount, &statusRaw, &reqCommentRaw,
		&out.OnTimeout, &escalateRaw, &out.DecidedBy, &decidedAtRaw, &out.Comment, &expiresAtRaw,
		&out.Version, &createdRaw, &updatedRaw,
	); err != nil {
		return err
	}
	out.Status = workflows.ApprovalStatus(statusRaw)
	out.RequireCommentOnReject = parseDBBool(reqCommentRaw)
	out.Summary = unmarshalMap(summaryRaw)
	out.ApproverRoles = unmarshalStringSlice(rolesRaw)
	out.ApproverPermissions = unmarshalStringSlice(permsRaw)
	out.ApproverUsers = unmarshalStringSlice(usersRaw)
	out.EscalateRoles = unmarshalStringSlice(escalateRaw)
	var err error
	if out.DecidedAt, err = parseNullableDBTime(decidedAtRaw); err != nil {
		return err
	}
	if out.ExpiresAt, err = parseNullableDBTime(expiresAtRaw); err != nil {
		return err
	}
	if out.CreatedAt, err = parseDBTime(createdRaw); err != nil {
		return err
	}
	if out.UpdatedAt, err = parseDBTime(updatedRaw); err != nil {
		return err
	}
	return nil
}

func parseDBBool(v any) bool {
	switch typed := v.(type) {
	case bool:
		return typed
	case int64:
		return typed != 0
	case int:
		return typed != 0
	case string:
		return typed == "1" || strings.EqualFold(typed, "true")
	case []byte:
		return parseDBBool(string(typed))
	default:
		return false
	}
}

func marshalJSONValue(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return fallback
	}
	return string(b)
}

func marshalStringSlice(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func unmarshalMap(raw string) map[string]any {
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

func unmarshalStringSlice(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func newApprovalID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}
