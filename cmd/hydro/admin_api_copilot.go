package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	aicore "github.com/hydrohq/hydrogo/internal/ai"
	"github.com/hydrohq/hydrogo/internal/ai/prompts"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/modules/site"
)

const copilotActionsSettingKey = "ai.copilot.actions"
const maxStoredCopilotActions = 50

type copilotRequestPayload struct {
	Prompt string `json:"prompt"`
}

func (a *serveApp) currentWorkspaceTenantID(r *http.Request) string {
	if scope, err := tenant.FromContext(r.Context()); err == nil && strings.TrimSpace(scope.TenantID) != "" {
		return strings.TrimSpace(scope.TenantID)
	}
	return "default"
}

func requireCopilotAccess(w http.ResponseWriter, r *http.Request) bool {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusUnauthorized, "unauthorized", nil)
		return false
	}
	if !auth.Can(user, auth.PermissionContentWrite) && !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return false
	}
	return true
}

func (a *serveApp) adminAICopilotHandler(w http.ResponseWriter, r *http.Request) {
	if !requireCopilotAccess(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var payload copilotRequestPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid JSON payload", nil)
		return
	}
	prompt := strings.TrimSpace(payload.Prompt)
	if prompt == "" {
		api.WriteError(w, r, http.StatusBadRequest, "prompt is required", nil)
		return
	}

	tenantID := a.currentWorkspaceTenantID(r)
	dialect := string(a.cfg.Database.Dialect)

	var gov tenant.Governance
	if a.db != nil {
		loaded, err := tenant.GetGovernance(r.Context(), a.db, dialect, tenantID)
		if err != nil && !errors.Is(err, tenant.ErrGovernanceNotFound) {
			api.WriteError(w, r, http.StatusInternalServerError, "failed to load workspace AI governance", nil)
			return
		}
		gov = loaded
		if !gov.AIEnabled {
			api.WriteError(w, r, http.StatusForbidden, "AI Copilot is disabled for this workspace", nil)
			return
		}
		if _, err := tenant.ConsumeAITokens(r.Context(), a.db, dialect, tenantID, 0); err != nil {
			if errors.Is(err, tenant.ErrAIQuotaExceeded) {
				api.WriteError(w, r, http.StatusTooManyRequests, "monthly AI token quota exceeded for this workspace", nil)
				return
			}
			if errors.Is(err, tenant.ErrAIDisabled) {
				api.WriteError(w, r, http.StatusForbidden, "AI Copilot is disabled for this workspace", nil)
				return
			}
			api.WriteError(w, r, http.StatusInternalServerError, "failed to check the workspace AI quota", nil)
			return
		}
	} else {
		gov = tenant.DefaultGovernance(tenantID)
	}

	defs := a.contentTypesForContext(r.Context())
	schemasSnapshot, recordsSnapshot := a.buildCopilotWorkspaceContext(r.Context(), defs)

	plan, tokensUsed, err := a.generateWorkspaceCopilotPlan(r.Context(), gov, prompt, defs, schemasSnapshot, recordsSnapshot)
	if a.db != nil && tokensUsed > 0 {
		updatedGov, consumeErr := tenant.ConsumeAITokens(r.Context(), a.db, dialect, tenantID, tokensUsed)
		if consumeErr != nil {
			if errors.Is(consumeErr, tenant.ErrAIQuotaExceeded) {
				api.WriteError(w, r, http.StatusTooManyRequests, "monthly AI token quota exceeded for this workspace; nothing was changed", nil)
				return
			}
			api.WriteError(w, r, http.StatusInternalServerError, "failed to record AI token usage; nothing was changed", nil)
			return
		}
		gov = updatedGov
	}
	if err != nil {
		api.WriteError(w, r, http.StatusBadGateway, fmt.Sprintf("AI Copilot generation failed: %v", err), nil)
		return
	}
	if err := validateCopilotOperations(plan.Operations, defs); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	executedOps, execErr := a.executeCopilotOperations(r.Context(), plan.Operations)
	if execErr != nil {
		api.WriteError(w, r, http.StatusBadRequest, execErr.Error(), nil)
		return
	}

	pMeta, _ := prompts.Load("copilot_system")
	var pID, pVer, pHash string
	if pMeta != nil {
		pID = pMeta.ID
		pVer = pMeta.Version
		pHash = pMeta.Hash
	}
	plan.PromptID = pID
	plan.PromptVersion = pVer
	plan.PromptHash = pHash

	actionLog := aicore.CopilotActionLog{
		ID:            newCopilotActionID(),
		TenantID:      tenantID,
		Prompt:        prompt,
		Reply:         plan.Reply,
		Operations:    executedOps,
		Provider:      gov.AIProvider,
		Model:         gov.AIModel,
		TokensUsed:    tokensUsed,
		Undone:        false,
		PromptID:      pID,
		PromptVersion: pVer,
		PromptHash:    pHash,
		CreatedAt:     time.Now().UTC(),
	}
	a.prependCopilotActionLog(r.Context(), tenantID, actionLog)

	api.WriteData(w, http.StatusOK, map[string]any{
		"reply":      plan.Reply,
		"action_log": actionLog,
		"governance": gov,
	}, nil)
}

func (a *serveApp) adminAIActionsListHandler(w http.ResponseWriter, r *http.Request) {
	if !requireCopilotAccess(w, r) {
		return
	}
	tenantID := a.currentWorkspaceTenantID(r)
	dialect := string(a.cfg.Database.Dialect)
	gov := tenant.DefaultGovernance(tenantID)
	if a.db != nil {
		if loaded, err := tenant.GetGovernance(r.Context(), a.db, dialect, tenantID); err == nil {
			gov = loaded
		}
	}
	logs := a.loadCopilotActionLogs(r.Context(), tenantID)
	api.WriteData(w, http.StatusOK, map[string]any{
		"actions":    logs,
		"governance": gov,
	}, nil)
}

func (a *serveApp) adminAIActionUndoHandler(w http.ResponseWriter, r *http.Request) {
	if !requireCopilotAccess(w, r) {
		return
	}
	actionID := strings.TrimSpace(r.PathValue("id"))
	if actionID == "" {
		api.WriteError(w, r, http.StatusBadRequest, "action id is required", nil)
		return
	}
	tenantID := a.currentWorkspaceTenantID(r)
	logs := a.loadCopilotActionLogs(r.Context(), tenantID)
	targetIdx := -1
	for i := range logs {
		if logs[i].ID == actionID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		api.WriteError(w, r, http.StatusNotFound, "copilot action not found", nil)
		return
	}
	if logs[targetIdx].Undone {
		api.WriteError(w, r, http.StatusBadRequest, "copilot action has already been undone", nil)
		return
	}

	if err := a.undoCopilotOperations(r.Context(), logs[targetIdx].Operations); err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, fmt.Sprintf("failed to undo copilot action: %v", err), nil)
		return
	}

	now := time.Now().UTC()
	logs[targetIdx].Undone = true
	logs[targetIdx].UndoneAt = &now
	a.saveCopilotActionLogs(r.Context(), tenantID, logs)

	api.WriteData(w, http.StatusOK, map[string]any{
		"action_log": logs[targetIdx],
	}, nil)
}

func (a *serveApp) buildCopilotWorkspaceContext(ctx context.Context, defs []contenttypes.Definition) (string, string) {
	type fieldDesc struct {
		ID       string `json:"id"`
		Kind     string `json:"kind"`
		Required bool   `json:"required,omitempty"`
	}
	type schemaDesc struct {
		ID     string      `json:"id"`
		Label  string      `json:"label"`
		Fields []fieldDesc `json:"fields"`
	}
	schemas := make([]schemaDesc, 0, len(defs))

	user := auth.UserFromContext(ctx)
	policy := a.copilotContentPolicy(user)
	for _, def := range defs {
		perm := def.Permissions.For(false)
		if perm == "" {
			perm = auth.PermissionContentRead
		}
		if policy.Can != nil && !policy.Can(perm) {
			continue
		}
		fields := make([]fieldDesc, 0, len(def.Fields))
		for _, f := range def.Fields {
			if !policy.FieldReadable(f) {
				continue
			}
			fields = append(fields, fieldDesc{
				ID:       f.ID,
				Kind:     string(f.Kind),
				Required: f.Required,
			})
		}
		schemas = append(schemas, schemaDesc{
			ID:     def.ID,
			Label:  def.Label,
			Fields: fields,
		})
	}

	schemasJSON, _ := json.Marshal(schemas)
	// Live customer records, order notes, and phone numbers are excluded from the prompt
	// to protect customer privacy and prevent indirect prompt injection.
	return string(schemasJSON), "{}"
}

func (a *serveApp) generateWorkspaceCopilotPlan(
	ctx context.Context,
	gov tenant.Governance,
	prompt string,
	defs []contenttypes.Definition,
	schemasJSON string,
	recordsJSON string,
) (aicore.CopilotPlan, int64, error) {
	apiKey := ""
	if gov.HasCustomAPIKey && strings.TrimSpace(gov.AIEncryptedAPIKey) != "" {
		decrypted, err := aicore.DecryptAPIKey(gov.AIEncryptedAPIKey, a.aiMasterSecret())
		if err != nil {
			return aicore.CopilotPlan{}, 0, fmt.Errorf("failed to decrypt workspace AI API key: %w", err)
		}
		apiKey = strings.TrimSpace(decrypted)
	}
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("HYDRO_AI_API_KEY"))
	}

	provider := strings.ToLower(strings.TrimSpace(gov.AIProvider))
	if provider == "" {
		provider = "gemini"
	}

	endpoint := aiEndpointFromEnv()
	if apiKey != "" || provider == "ollama" || provider == "vllm" || provider == "local" || (provider == "openai_compatible" && endpoint != "") {
		var auditSink aicore.AuditSink
		if a.authHTTP.Audit != nil {
			if detailed, ok := a.authHTTP.Audit.(auth.DetailedAuditRecorder); ok {
				auditSink = detailed
			}
		}
		var actorID string
		if user := auth.UserFromContext(ctx); user != nil {
			actorID = user.ID
		}
		budget := aicore.BudgetPolicy{
			MaxDailyTokens:     gov.AIBudget.MaxDailyTokens,
			MaxMonthlyTokens:   gov.AIBudget.MaxMonthlyTokens,
			MaxMonthlyMicroUSD: gov.AIBudget.MaxMonthlyMicroUSD,
		}
		if budget.MaxMonthlyTokens == 0 {
			budget.MaxMonthlyTokens = gov.AIMonthlyTokenLimit
		}
		adapter := aicore.AuditedAdapter{
			Inner: aicore.NewAdapter(aicore.AdapterConfig{
				Provider: provider,
				Model:    gov.AIModel,
				APIKey:   apiKey,
				Endpoint: endpoint,
			}),
			Provider: provider,
			Model:    gov.AIModel,
			TenantID: gov.TenantID,
			ActorID:  actorID,
			Endpoint: endpoint,
			Budget:   budget,
			Ledger:   a.getAILedger(),
			Audit:    auditSink,
		}
		sysPrompt := aicore.BuildCopilotSystemPrompt(gov.DisplayName, schemasJSON, recordsJSON)
		resp, err := adapter.Generate(ctx, aicore.ChatRequest{
			SystemPrompt: sysPrompt,
			Messages: []aicore.ChatMessage{
				{Role: "user", Content: prompt},
			},
			JSONMode: true,
		})
		if err != nil {
			return aicore.CopilotPlan{}, 0, err
		}
		plan, err := aicore.ParseCopilotPlan(resp.Content)
		if err != nil {
			return aicore.CopilotPlan{}, resp.TokensUsed, err
		}
		tokens := resp.TokensUsed
		if tokens <= 0 {
			tokens = int64((len(sysPrompt) + len(prompt) + len(resp.Content)) / 4)
		}
		return plan, tokens, nil
	}

	// Local deterministic planner when no external LLM key is configured.
	plan := a.localHeuristicCopilotPlan(ctx, prompt, defs)
	tokens := int64((len(prompt) + len(plan.Reply)) / 3)
	if tokens < 25 {
		tokens = 25
	}
	return plan, tokens, nil
}

func (a *serveApp) localHeuristicCopilotPlan(ctx context.Context, prompt string, defs []contenttypes.Definition) aicore.CopilotPlan {
	// An explicit JSON plan passed as the prompt is a dev/test affordance only:
	// in production the prompt must never be executable input, or any
	// authenticated caller could write arbitrary records through it.
	if a.devMode && strings.HasPrefix(strings.TrimSpace(prompt), "{") {
		if plan, err := aicore.ParseCopilotPlan(prompt); err == nil && plan.Reply != "" {
			return plan
		}
	}

	lower := strings.ToLower(prompt)
	var ops []aicore.CopilotOperation

	// Check for settings collections (either store_settings or site_settings)
	for _, def := range defs {
		if (def.ID == "store_settings" || def.ID == "site_settings") && a.collectionService.Repository != nil {
			recs, _ := a.collectionService.QueryRecords(ctx, def.ID, collections.Query{Limit: 1})
			if len(recs) > 0 {
				rec := recs[0]
				updates := map[string]any{}

				// Available fields in definition
				hasField := make(map[string]bool, len(def.Fields))
				for _, f := range def.Fields {
					hasField[f.ID] = true
				}

				// 1. Theme and color palette
				if strings.Contains(lower, "dark") || strings.Contains(lower, "black") {
					if hasField["bg_tone"] {
						updates["bg_tone"] = "#09090B"
					}
					if hasField["primary_color"] {
						updates["primary_color"] = "#FAFAFA"
					}
				} else if strings.Contains(lower, "light") || strings.Contains(lower, "cream") || strings.Contains(lower, "white") {
					if hasField["bg_tone"] {
						updates["bg_tone"] = "#FAF8F5"
					}
					if hasField["primary_color"] {
						updates["primary_color"] = "#18181B"
					}
				}

				if strings.Contains(lower, "gold") {
					if hasField["primary_color"] {
						updates["primary_color"] = "#D4AF37"
					}
					if hasField["accent_color"] {
						updates["accent_color"] = "#D4AF37"
					}
				} else if strings.Contains(lower, "emerald") || strings.Contains(lower, "green") {
					if hasField["primary_color"] {
						updates["primary_color"] = "#059669"
					}
				} else if strings.Contains(lower, "blue") || strings.Contains(lower, "cobalt") {
					if hasField["primary_color"] {
						updates["primary_color"] = "#2563EB"
					}
				} else if strings.Contains(lower, "kehribar") || strings.Contains(lower, "amber") || strings.Contains(lower, "turuncu") {
					if hasField["primary_color"] {
						updates["primary_color"] = "#D97706"
					}
				}

				// Check for explicit hex color (#xxxxxx)
				for _, word := range strings.Fields(prompt) {
					if strings.HasPrefix(word, "#") && (len(word) == 7 || len(word) == 4) {
						if hasField["primary_color"] {
							updates["primary_color"] = word
						}
						break
					}
				}

				// 2. Typography presets
				if hasField["font_preset"] {
					if strings.Contains(lower, "geist") || strings.Contains(lower, "v0") {
						updates["font_preset"] = "v0_geist"
					} else if strings.Contains(lower, "playfair") {
						updates["font_preset"] = "editorial_playfair"
					} else if strings.Contains(lower, "garamond") {
						updates["font_preset"] = "artisan_garamond"
					} else if strings.Contains(lower, "cinzel") {
						updates["font_preset"] = "monumental_cinzel"
					} else if strings.Contains(lower, "syne") {
						updates["font_preset"] = "avantgarde_syne"
					} else if strings.Contains(lower, "jakarta") || strings.Contains(lower, "grotesk") {
						updates["font_preset"] = "modern_grotesk"
					}
				}

				// 3. Title / Slogan extraction if provided in quotes
				if strings.Contains(lower, "title") || strings.Contains(lower, "headline") {
					if start := strings.Index(prompt, "\""); start != -1 {
						if end := strings.Index(prompt[start+1:], "\""); end != -1 {
							quoted := prompt[start+1 : start+1+end]
							if hasField["hero_title"] {
								updates["hero_title"] = quoted
							} else if hasField["title"] {
								updates["title"] = quoted
							}
						}
					}
				}

				if len(updates) > 0 {
					ops = append(ops, aicore.CopilotOperation{
						Op:           "update",
						CollectionID: def.ID,
						RecordID:     rec.ID,
						Data:         updates,
					})
					return aicore.CopilotPlan{
						Reply:      "Your design and theme settings were updated to match your request. You can undo this from the panel at any time.",
						Operations: ops,
					}
				}
			}
		}
	}

	return aicore.CopilotPlan{
		Reply:      "Your request was received and reviewed by the workspace assistant.",
		Operations: ops,
	}
}

// validateCopilotOperations delegates validation to the core AI package.
func validateCopilotOperations(ops []aicore.CopilotOperation, defs []contenttypes.Definition) error {
	return aicore.ValidateCopilotOperations(ops, defs)
}

func (a *serveApp) copilotContentPolicy(user *auth.User) contenttypes.Policy {
	subject := ""
	if user != nil {
		subject = user.Email
	}
	return contenttypes.Policy{
		Service: a.collectionService,
		Subject: subject,
		Can: func(permission string) bool {
			return user != nil && user.Active && (activePlatformAdmin(user) || auth.Can(user, permission))
		},
	}
}

func (a *serveApp) copilotDefinition(ctx context.Context, colID string) (contenttypes.Definition, bool) {
	for _, def := range a.contentTypesForContext(ctx) {
		if def.ID == colID {
			return def, true
		}
	}
	return contenttypes.Definition{}, false
}

func (a *serveApp) executeCopilotOperations(ctx context.Context, ops []aicore.CopilotOperation) ([]aicore.CopilotOperation, error) {
	if len(ops) == 0 || a.collectionService.Repository == nil {
		return ops, nil
	}
	user := auth.UserFromContext(ctx)
	policy := a.copilotContentPolicy(user)
	executed := make([]aicore.CopilotOperation, 0, len(ops))
	for _, op := range ops {
		action := strings.ToLower(strings.TrimSpace(op.Op))
		colID := strings.TrimSpace(op.CollectionID)
		recID := strings.TrimSpace(op.RecordID)
		if colID == "" {
			return nil, errors.New("copilot operation is missing collection_id")
		}
		def, hasDef := a.copilotDefinition(ctx, colID)
		if hasDef {
			perm := def.Permissions.For(true)
			if perm == "" {
				perm = auth.PermissionContentWrite
			}
			if !policy.Can(perm) {
				return nil, fmt.Errorf("forbidden: requires %s for %s", perm, colID)
			}
		} else if !policy.Can(auth.PermissionContentWrite) {
			return nil, fmt.Errorf("forbidden: requires %s", auth.PermissionContentWrite)
		}

		switch action {
		case "create":
			data := cloneMap(op.Data)
			if data == nil {
				data = map[string]any{}
			}
			if hasDef {
				if err := policy.ScopeWritePayload(ctx, def, "", data); err != nil {
					return nil, fmt.Errorf("create in %s forbidden: %w", colID, err)
				}
				if err := policy.GuardPeriod(ctx, def, "", data); err != nil {
					return nil, fmt.Errorf("create in %s blocked: %w", colID, err)
				}
				if _, err := policy.GuardWriteFields(ctx, def, "", data); err != nil {
					return nil, fmt.Errorf("create in %s forbidden: %w", colID, err)
				}
			}
			created, err := a.collectionService.CreateRecord(ctx, colID, data)
			if err != nil {
				return nil, fmt.Errorf("create in %s failed: %w", colID, err)
			}
			op.Op = "create"
			op.RecordID = created.ID
			op.Data = cloneMap(created.Data)
			executed = append(executed, op)

		case "update":
			if recID == "" {
				return nil, fmt.Errorf("update in %s requires record_id", colID)
			}
			existing, err := a.collectionService.GetRecord(ctx, colID, recID)
			if err != nil {
				return nil, fmt.Errorf("record %s/%s not found: %w", colID, recID, err)
			}
			op.BeforeData = cloneMap(existing.Data)
			op.Existed = true
			patch := cloneMap(op.Data)
			expectedVersion := 0
			if hasDef {
				if err := policy.ScopeWritePayload(ctx, def, recID, patch); err != nil {
					return nil, fmt.Errorf("update %s/%s forbidden: %w", colID, recID, err)
				}
				if err := policy.GuardPeriod(ctx, def, recID, patch); err != nil {
					return nil, fmt.Errorf("update %s/%s blocked: %w", colID, recID, err)
				}
				v, err := policy.GuardWriteFields(ctx, def, recID, patch)
				if err != nil {
					return nil, fmt.Errorf("update %s/%s forbidden: %w", colID, recID, err)
				}
				expectedVersion = v
			}
			merged := cloneMap(existing.Data)
			for k, v := range patch {
				merged[k] = v
			}
			var updated collections.Record
			if expectedVersion > 0 {
				updated, err = a.collectionService.UpdateRecordVersion(ctx, colID, recID, merged, expectedVersion)
			} else {
				updated, err = a.collectionService.UpdateRecord(ctx, colID, recID, merged)
			}
			if err != nil {
				return nil, fmt.Errorf("update %s/%s failed: %w", colID, recID, err)
			}
			op.Op = "update"
			op.Data = cloneMap(updated.Data)
			executed = append(executed, op)

		case "delete":
			if recID == "" {
				return nil, fmt.Errorf("delete in %s requires record_id", colID)
			}
			existing, err := a.collectionService.GetRecord(ctx, colID, recID)
			if err != nil {
				return nil, fmt.Errorf("record %s/%s not found: %w", colID, recID, err)
			}
			if hasDef {
				if err := policy.ScopeWritePayload(ctx, def, recID, map[string]any{}); err != nil {
					return nil, fmt.Errorf("delete %s/%s forbidden: %w", colID, recID, err)
				}
				if err := policy.GuardPeriod(ctx, def, recID, nil); err != nil {
					return nil, fmt.Errorf("delete %s/%s blocked: %w", colID, recID, err)
				}
			}
			op.BeforeData = cloneMap(existing.Data)
			op.Existed = true
			if err := a.collectionService.DeleteRecord(ctx, colID, recID); err != nil {
				return nil, fmt.Errorf("delete %s/%s failed: %w", colID, recID, err)
			}
			op.Op = "delete"
			executed = append(executed, op)

		default:
			return nil, fmt.Errorf("unsupported copilot operation %q", op.Op)
		}
	}
	return executed, nil
}

func (a *serveApp) undoCopilotOperations(ctx context.Context, ops []aicore.CopilotOperation) error {
	if len(ops) == 0 || a.collectionService.Repository == nil {
		return nil
	}
	user := auth.UserFromContext(ctx)
	policy := a.copilotContentPolicy(user)
	for i := len(ops) - 1; i >= 0; i-- {
		op := ops[i]
		def, hasDef := a.copilotDefinition(ctx, op.CollectionID)
		if hasDef {
			perm := def.Permissions.For(true)
			if perm == "" {
				perm = auth.PermissionContentWrite
			}
			if !policy.Can(perm) {
				return fmt.Errorf("forbidden: requires %s for %s", perm, op.CollectionID)
			}
		} else if !policy.Can(auth.PermissionContentWrite) {
			return fmt.Errorf("forbidden: requires %s", auth.PermissionContentWrite)
		}
		switch op.Op {
		case "create":
			if op.RecordID != "" {
				if hasDef {
					if err := policy.ScopeWritePayload(ctx, def, op.RecordID, map[string]any{}); err != nil {
						return err
					}
					if err := policy.GuardPeriod(ctx, def, op.RecordID, nil); err != nil {
						return err
					}
				}
				if err := a.collectionService.DeleteRecord(ctx, op.CollectionID, op.RecordID); err != nil {
					return err
				}
			}
		case "update":
			if op.RecordID != "" && op.BeforeData != nil {
				data := cloneMap(op.BeforeData)
				expectedVersion := 0
				if hasDef {
					if err := policy.ScopeWritePayload(ctx, def, op.RecordID, data); err != nil {
						return err
					}
					if err := policy.GuardPeriod(ctx, def, op.RecordID, data); err != nil {
						return err
					}
					v, err := policy.GuardWriteFields(ctx, def, op.RecordID, data)
					if err != nil {
						return err
					}
					expectedVersion = v
				}
				if expectedVersion > 0 {
					if _, err := a.collectionService.UpdateRecordVersion(ctx, op.CollectionID, op.RecordID, data, expectedVersion); err != nil {
						return err
					}
				} else {
					if _, err := a.collectionService.UpdateRecord(ctx, op.CollectionID, op.RecordID, data); err != nil {
						return err
					}
				}
			}
		case "delete":
			if op.RecordID != "" {
				if _, err := a.collectionService.RestoreTrashedRecord(ctx, op.CollectionID, op.RecordID); err == nil {
					continue
				} else if !errors.Is(err, collections.ErrTrashNotFound) {
					return err
				}
			}
			if op.BeforeData != nil {
				data := cloneMap(op.BeforeData)
				if hasDef {
					if err := policy.ScopeWritePayload(ctx, def, "", data); err != nil {
						return err
					}
					if err := policy.GuardPeriod(ctx, def, "", data); err != nil {
						return err
					}
					if _, err := policy.GuardWriteFields(ctx, def, "", data); err != nil {
						return err
					}
				}
				if _, err := a.collectionService.CreateRecord(ctx, op.CollectionID, data); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (a *serveApp) loadCopilotActionLogs(ctx context.Context, tenantID string) []aicore.CopilotActionLog {
	if a.modules["site"] && a.db != nil {
		if setting, found, err := a.siteStore.GetSetting(ctx, a.db, copilotActionsSettingKey); err == nil && found && strings.TrimSpace(setting.Value) != "" {
			var logs []aicore.CopilotActionLog
			if jsonErr := json.Unmarshal([]byte(setting.Value), &logs); jsonErr == nil {
				return logs
			}
		}
	}
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	if a.copilotLogs == nil {
		return []aicore.CopilotActionLog{}
	}
	out := make([]aicore.CopilotActionLog, len(a.copilotLogs[tenantID]))
	copy(out, a.copilotLogs[tenantID])
	return out
}

func (a *serveApp) saveCopilotActionLogs(ctx context.Context, tenantID string, logs []aicore.CopilotActionLog) {
	if len(logs) > maxStoredCopilotActions {
		logs = logs[:maxStoredCopilotActions]
	}
	a.stateMu.Lock()
	if a.copilotLogs == nil {
		a.copilotLogs = make(map[string][]aicore.CopilotActionLog)
	}
	cp := make([]aicore.CopilotActionLog, len(logs))
	copy(cp, logs)
	a.copilotLogs[tenantID] = cp
	a.stateMu.Unlock()

	if a.modules["site"] && a.db != nil {
		if raw, err := json.Marshal(logs); err == nil {
			_ = a.siteStore.UpsertSetting(ctx, a.db, site.Setting{
				Key:       copilotActionsSettingKey,
				Value:     string(raw),
				Public:    false,
				UpdatedAt: time.Now().UTC(),
			})
		}
	}
}

func (a *serveApp) prependCopilotActionLog(ctx context.Context, tenantID string, entry aicore.CopilotActionLog) {
	existing := a.loadCopilotActionLogs(ctx, tenantID)
	updated := append([]aicore.CopilotActionLog{entry}, existing...)
	a.saveCopilotActionLogs(ctx, tenantID, updated)
}

func newCopilotActionID() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	return "act_" + hex.EncodeToString(raw[:])
}

func cloneMap(in map[string]any) map[string]any {
	return aicore.CloneMap(in)
}
