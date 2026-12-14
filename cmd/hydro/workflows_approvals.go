package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

const maxApprovalDecisionBodyBytes = 64 << 10

type approvalItemPayload struct {
	workflows.Approval
	CanDecide bool `json:"can_decide"`
}

type approvalDecisionRequest struct {
	Comment string `json:"comment"`
	Version int    `json:"version"`
}

func (a *serveApp) publishApprovalEvent(ctx context.Context, eventName string, approval workflows.Approval) {
	if a == nil || a.realtimeHub == nil {
		return
	}
	pub := extensionRealtimePublisher{app: a}
	payload := map[string]any{
		"event":          eventName,
		"approval_id":    approval.ID,
		"run_id":         approval.RunID,
		"workflow_id":    approval.WorkflowID,
		"step_id":        approval.StepID,
		"status":         approval.Status,
		"approved_count": approval.ApprovedCount,
		"min_approvals":  approval.MinApprovals,
		"version":        approval.Version,
	}
	_ = pub.Publish(ctx, "staff:approvals", payload)
	_ = pub.Publish(ctx, "staff:sidebar", map[string]any{
		"event":       eventName,
		"approval_id": approval.ID,
	})
}

func (a *serveApp) approvalPrincipalFor(user *auth.User, approvals ...workflows.Approval) workflows.ApproverPrincipal {
	if user == nil || !user.Active {
		return workflows.ApproverPrincipal{}
	}
	perms := make(map[string]bool)
	for _, perm := range auth.KnownPermissions {
		if auth.Can(user, perm) {
			perms[perm] = true
		}
	}
	for perm := range user.PermissionOverrides {
		if auth.Can(user, perm) {
			perms[perm] = true
		}
	}
	for _, app := range approvals {
		for _, perm := range app.ApproverPermissions {
			trimmed := strings.TrimSpace(perm)
			if trimmed != "" && auth.Can(user, trimmed) {
				perms[trimmed] = true
			}
		}
	}
	return workflows.ApproverPrincipal{
		UserID:      user.ID,
		Role:        string(user.Role),
		Permissions: perms,
		IsAdmin:     user.Role == auth.RoleAdmin,
	}
}

func (a *serveApp) countEligiblePendingApprovals(ctx context.Context, user *auth.User) int {
	if a == nil || !a.modules["workflows"] || a.workflowEngine == nil || a.workflowEngine.Approvals == nil || user == nil || !user.Active {
		return 0
	}
	items, err := a.workflowEngine.Approvals.ListApprovals(ctx, workflows.ListApprovalsFilter{
		Status: workflows.ApprovalPending,
		Limit:  200,
	})
	if err != nil || len(items) == 0 {
		return 0
	}
	principal := a.approvalPrincipalFor(user, items...)
	count := 0
	for _, item := range items {
		if item.AllowsPrincipal(principal) {
			count++
		}
	}
	return count
}

func (a *serveApp) adminApprovalsListHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusUnauthorized, "unauthorized", nil)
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
	status := workflows.ApprovalStatus(strings.TrimSpace(r.URL.Query().Get("status")))
	if strings.EqualFold(string(status), "all") {
		status = ""
	}
	scopeAll := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scope")), "all")
	if scopeAll && user.Role != auth.RoleAdmin {
		api.WriteError(w, r, http.StatusForbidden, "only administrators may list all approvals", nil)
		return
	}

	items, err := a.workflowStore.ListApprovals(r.Context(), workflows.ListApprovalsFilter{
		Status:     status,
		WorkflowID: strings.TrimSpace(r.URL.Query().Get("workflow_id")),
		RunID:      strings.TrimSpace(r.URL.Query().Get("run_id")),
		Limit:      limit,
	})
	if err != nil {
		api.WriteInternalError(w, r, "could not list workflow approvals", err)
		return
	}
	principal := a.approvalPrincipalFor(user, items...)
	visible := make([]approvalItemPayload, 0, len(items))
	for _, item := range items {
		eligible := item.AllowsPrincipal(principal)
		if !eligible && !scopeAll {
			continue
		}
		visible = append(visible, approvalItemPayload{
			Approval:  item,
			CanDecide: eligible,
		})
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{"approvals": visible}, nil)
}

func (a *serveApp) adminApprovalGetHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusUnauthorized, "unauthorized", nil)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "approval id is required", nil)
		return
	}
	item, err := a.workflowStore.GetApproval(r.Context(), id)
	if err != nil {
		if errors.Is(err, workflows.ErrApprovalNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "workflow approval not found", nil)
			return
		}
		api.WriteInternalError(w, r, "could not load workflow approval", err)
		return
	}
	principal := a.approvalPrincipalFor(user, item)
	eligible := item.AllowsPrincipal(principal)
	if !eligible && !(user.Role == auth.RoleAdmin && strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scope")), "all")) {
		api.WriteError(w, r, http.StatusForbidden, "you are not authorized to view this approval", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{
		"approval": approvalItemPayload{Approval: item, CanDecide: eligible},
	}, nil)
}

func (a *serveApp) adminApprovalDecideHandler(decision string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := auth.UserFromContext(r.Context())
		if user == nil || !user.Active {
			api.WriteError(w, r, http.StatusUnauthorized, "unauthorized", nil)
			return
		}
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			api.WriteError(w, r, http.StatusBadRequest, "approval id is required", nil)
			return
		}
		var body approvalDecisionRequest
		if r.ContentLength != 0 {
			if !api.DecodeJSON(w, r, &body, maxApprovalDecisionBodyBytes) {
				return
			}
		}
		idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if len(idemKey) > 191 {
			api.WriteValidation(w, r, map[string]string{"idempotency_key": "must not exceed 191 characters"})
			return
		}

		// Load approval first only to resolve any custom approver permissions against user overrides.
		var principal workflows.ApproverPrincipal
		if existing, err := a.workflowStore.GetApproval(r.Context(), id); err == nil {
			principal = a.approvalPrincipalFor(user, existing)
		} else {
			principal = a.approvalPrincipalFor(user)
		}

		updated, dec, run, recorded, err := a.workflowEngine.DecideApproval(r.Context(), id, principal, decision, body.Comment, body.Version, idemKey)
		if err != nil {
			switch {
			case errors.Is(err, workflows.ErrApprovalNotFound):
				api.WriteError(w, r, http.StatusNotFound, err.Error(), nil)
			case errors.Is(err, workflows.ErrApprovalForbidden):
				api.WriteError(w, r, http.StatusForbidden, err.Error(), nil)
			case errors.Is(err, workflows.ErrApprovalCommentRequired):
				api.WriteValidation(w, r, map[string]string{"comment": "required when rejecting"})
			case errors.Is(err, workflows.ErrApprovalNotPending),
				errors.Is(err, workflows.ErrApprovalVersionConflict),
				errors.Is(err, workflows.ErrApprovalAlreadyDecided),
				errors.Is(err, workflows.ErrIdempotencyConflict):
				api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
			default:
				api.WriteInternalError(w, r, "could not record approval decision", err)
			}
			return
		}

		if recorded && a.auditRecorder != nil {
			_ = a.auditRecorder.Record(r.Context(), "workflow.approval."+decision, updated.ID)
		}
		api.WriteData(w, http.StatusOK, map[string]any{
			"approval": approvalItemPayload{Approval: updated, CanDecide: updated.AllowsPrincipal(principal)},
			"decision": dec,
			"run":      run,
		}, nil)
	}
}
