package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"gopkg.in/yaml.v3"
)

func (h *Handler) toolListContentTypes(ctx context.Context) (ToolCallResult, error) {
	types := h.contentTypes(ctx)

	data, err := json.MarshalIndent(types, "", "  ")
	if err != nil {
		return ToolCallResult{IsError: true}, err
	}

	return ToolCallResult{
		Content: []ToolContent{
			{
				Type: "text",
				Text: string(data),
			},
		},
	}, nil
}

func (h *Handler) toolDefineContentType(ctx context.Context, args json.RawMessage) (ToolCallResult, error) {
	var input struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Label       string `json:"label"`
		Description string `json:"description"`
		Public      bool   `json:"public"`
		Drafts      bool   `json:"drafts"`
		Fields      []struct {
			contenttypes.Field
			Name string `json:"name"`
		} `json:"fields"`
		DefinitionYAML string `json:"definition_yaml"`
	}

	if err := json.Unmarshal(args, &input); err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "invalid JSON arguments"}}}, nil
	}

	id := strings.TrimSpace(strings.ToLower(input.ID))
	if id == "" {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "collection id is required"}}}, nil
	}

	var def contenttypes.Definition
	if strings.TrimSpace(input.DefinitionYAML) != "" {
		if err := yaml.Unmarshal([]byte(input.DefinitionYAML), &def); err != nil {
			return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("YAML parse error: %v", err)}}}, nil
		}
	} else {
		lbl := input.Label
		if lbl == "" {
			lbl = input.Name
		}
		fields := make([]contenttypes.Field, 0, len(input.Fields))
		for _, rf := range input.Fields {
			f := rf.Field
			if f.Label == "" && rf.Name != "" {
				f.Label = rf.Name
			}
			fields = append(fields, f)
		}
		def = contenttypes.Definition{
			ID:          id,
			Label:       lbl,
			Description: input.Description,
			Public:      input.Public,
			Drafts:      input.Drafts,
			Fields:      fields,
		}
	}

	if def.ID == "" {
		def.ID = id
	}
	if def.Label == "" {
		def.Label = strings.ToUpper(def.ID[:1]) + def.ID[1:]
	}

	if err := def.Validate(); err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("schema validation failed: %v", err)}}}, nil
	}

	dir := h.cfg.ContentTypesDir
	if dir == "" {
		dir = "content-types"
	}
	if h.cfg.RequireTenantScope {
		scope, err := tenant.FromContext(ctx)
		if err != nil || scope.TenantID == "" {
			return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "tenant scope required to define content type"}}}, nil
		}
		dir = filepath.Join(dir, "tenants", scope.TenantID)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("failed to create directory: %v", err)}}}, nil
	}

	yamlBytes, err := yaml.Marshal(def)
	if err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("failed to serialize YAML: %v", err)}}}, nil
	}

	filePath := filepath.Join(dir, def.ID+".yaml")
	if err := os.WriteFile(filePath, yamlBytes, 0o600); err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("failed to write definition file: %v", err)}}}, nil
	}

	if h.cfg.SyncSchema != nil {
		if err := h.cfg.SyncSchema(ctx, def); err != nil {
			return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("failed to sync runtime schema: %v", err)}}}, nil
		}
	}

	h.recordAudit(ctx, "content_type.defined", def.ID, nil, yamlBytes)

	return ToolCallResult{
		Content: []ToolContent{
			{
				Type: "text",
				Text: fmt.Sprintf("Successfully provisioned content type '%s' at %s", def.ID, filePath),
			},
		},
	}, nil
}

func (h *Handler) toolQueryCollection(ctx context.Context, args json.RawMessage) (ToolCallResult, error) {
	var input struct {
		Type   string `json:"type"`
		Limit  int    `json:"limit"`
		Offset int    `json:"offset"`
		Sort   string `json:"sort"`
		Search string `json:"search"`
		Status string `json:"status"`
	}

	if err := json.Unmarshal(args, &input); err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "invalid JSON arguments"}}}, nil
	}

	if input.Type == "" {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "type is required"}}}, nil
	}
	def, hasDef, err := h.lookupTypeAndRequireAccess(ctx, input.Type, false)
	if err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
	}
	if input.Limit <= 0 || input.Limit > 100 {
		input.Limit = 20
	}

	q := collections.Query{
		Limit:  input.Limit,
		Offset: input.Offset,
		Sort:   collections.ParseSort(input.Sort),
	}
	policy := h.contentPolicy(ctx)
	if hasDef {
		if err := policy.CheckQueryFilters(def, q); err != nil {
			return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
		}
		if policy.IsOwnerRestricted(def) {
			if policy.Subject == "" {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "record owner identity is required"}}}, nil
			}
			q.Where = append(q.Where, collections.Condition{Field: def.Access.Owner, Op: collections.Equals, Value: policy.Subject})
		}
	}

	statusFilter := strings.TrimSpace(input.Status)
	if statusFilter != "" && !strings.EqualFold(statusFilter, "all") {
		stateField := "status"
		if hasDef && def.States != nil && def.States.Field != "" {
			stateField = def.States.Field
		}
		q.Where = append(q.Where, collections.Condition{Field: stateField, Op: collections.Equals, Value: statusFilter})
	}
	records, err := h.cfg.CollectionService.QueryRecords(ctx, input.Type, q)
	if err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("query error: %v", err)}}}, nil
	}
	searchLower := strings.ToLower(strings.TrimSpace(input.Search))
	if hasDef || searchLower != "" {
		filtered := make([]collections.Record, 0, len(records))
		for _, rec := range records {
			if hasDef && policy.IsOwnerRestricted(def) && !policy.OwnsRecord(def, rec) {
				continue
			}
			if hasDef {
				rec = policy.RedactRecord(def, rec)
			}
			if searchLower != "" {
				matched := false
				for _, v := range rec.Data {
					if str, ok := v.(string); ok && strings.Contains(strings.ToLower(str), searchLower) {
						matched = true
						break
					}
				}
				if !matched {
					continue
				}
			}
			filtered = append(filtered, rec)
		}
		records = filtered
	}

	resp := map[string]any{
		"items": records,
		"meta": map[string]any{
			"count":  len(records),
			"limit":  input.Limit,
			"offset": input.Offset,
		},
	}

	respJSON, _ := json.MarshalIndent(resp, "", "  ")
	return ToolCallResult{
		Content: []ToolContent{
			{
				Type: "text",
				Text: string(respJSON),
			},
		},
	}, nil
}

func (h *Handler) toolMutateRecord(ctx context.Context, args json.RawMessage) (ToolCallResult, error) {
	var input struct {
		Type      string         `json:"type"`
		Operation string         `json:"operation"`
		ID        string         `json:"id"`
		Data      map[string]any `json:"data"`
	}

	if err := json.Unmarshal(args, &input); err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "invalid JSON arguments"}}}, nil
	}

	if input.Type == "" || input.Operation == "" {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "type and operation are required"}}}, nil
	}
	def, hasDef, err := h.lookupTypeAndRequireAccess(ctx, input.Type, true)
	if err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
	}
	policy := h.contentPolicy(ctx)

	var resultRecord any
	var resultErr error

	switch input.Operation {
	case "create":
		data := make(map[string]any, len(input.Data))
		for k, v := range input.Data {
			data[k] = v
		}
		if hasDef {
			if err := policy.ScopeWritePayload(ctx, def, "", data); err != nil {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
			}
			if err := policy.GuardPeriod(ctx, def, "", data); err != nil {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
			}
			if _, err := policy.GuardWriteFields(ctx, def, "", data); err != nil {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
			}
		}
		created, err := h.cfg.CollectionService.CreateRecord(ctx, input.Type, data)
		if err != nil {
			resultErr = err
		} else {
			if hasDef {
				created = policy.RedactRecord(def, created)
			}
			resultRecord = created
			beforeJSON, _ := json.Marshal(map[string]any{"actor_type": "ai_agent"})
			afterJSON, _ := json.Marshal(map[string]any{"actor_type": "ai_agent", "data": created})
			h.recordAudit(ctx, "content.create", fmt.Sprintf("%s:%s", input.Type, created.ID), beforeJSON, afterJSON)
		}

	case "update":
		if input.ID == "" {
			return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "id is required for update"}}}, nil
		}
		existing, gErr := h.cfg.CollectionService.GetRecord(ctx, input.Type, input.ID)
		if gErr != nil {
			return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: gErr.Error()}}}, nil
		}
		data := make(map[string]any, len(existing.Data)+len(input.Data))
		for k, v := range existing.Data {
			data[k] = v
		}
		for k, v := range input.Data {
			if v == nil {
				delete(data, k)
			} else {
				data[k] = v
			}
		}
		expectedVersion := existing.Version
		if hasDef {
			if err := policy.ScopeWritePayload(ctx, def, input.ID, data); err != nil {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
			}
			if err := policy.GuardPeriod(ctx, def, input.ID, data); err != nil {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
			}
			v, err := policy.GuardWriteFields(ctx, def, input.ID, data)
			if err != nil {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
			}
			if v > 0 {
				expectedVersion = v
			}
		}
		var (
			updated collections.Record
			err     error
		)
		if expectedVersion > 0 {
			updated, err = h.cfg.CollectionService.UpdateRecordVersion(ctx, input.Type, input.ID, data, expectedVersion)
		} else {
			updated, err = h.cfg.CollectionService.UpdateRecord(ctx, input.Type, input.ID, data)
		}
		if err != nil {
			resultErr = err
		} else {
			if hasDef {
				updated = policy.RedactRecord(def, updated)
			}
			resultRecord = updated
			beforeJSON, _ := json.Marshal(map[string]any{"actor_type": "ai_agent"})
			afterJSON, _ := json.Marshal(map[string]any{"actor_type": "ai_agent", "data": updated})
			h.recordAudit(ctx, "content.update", fmt.Sprintf("%s:%s", input.Type, input.ID), beforeJSON, afterJSON)
		}

	case "delete":
		if input.ID == "" {
			return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "id is required for delete"}}}, nil
		}
		if hasDef {
			if err := policy.ScopeWritePayload(ctx, def, input.ID, map[string]any{}); err != nil {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
			}
			if err := policy.GuardPeriod(ctx, def, input.ID, nil); err != nil {
				return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
			}
		}
		err := h.cfg.CollectionService.DeleteRecord(ctx, input.Type, input.ID)
		if err != nil {
			resultErr = err
		} else {
			resultRecord = map[string]any{"deleted": true, "id": input.ID}
			beforeJSON, _ := json.Marshal(map[string]any{"actor_type": "ai_agent", "id": input.ID})
			afterJSON, _ := json.Marshal(map[string]any{"actor_type": "ai_agent", "deleted": true})
			h.recordAudit(ctx, "content.delete", fmt.Sprintf("%s:%s", input.Type, input.ID), beforeJSON, afterJSON)
		}

	default:
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("unsupported operation: %s", input.Operation)}}}, nil
	}

	if resultErr != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("mutation error: %v", resultErr)}}}, nil
	}

	respJSON, _ := json.MarshalIndent(resultRecord, "", "  ")
	return ToolCallResult{
		Content: []ToolContent{
			{
				Type: "text",
				Text: string(respJSON),
			},
		},
	}, nil
}

func (h *Handler) contentPolicy(ctx context.Context) contenttypes.Policy {
	principal := auth.PrincipalFromContext(ctx)
	user := auth.UserFromContext(ctx)
	subject := ""
	if user != nil {
		subject = user.Email
	}
	return contenttypes.Policy{
		Service: h.cfg.CollectionService,
		Subject: subject,
		Can: func(permission string) bool {
			if len(principal.Scopes) > 0 {
				for _, s := range principal.Scopes {
					if s == auth.ScopeAdmin || s == "agent:admin" || s == permission {
						return true
					}
				}
				return false
			}
			if user != nil {
				return user.Active && (user.Role == auth.RoleAdmin || auth.Can(user, permission))
			}
			return !h.cfg.RequireAuth
		},
	}
}

func (h *Handler) lookupTypeAndRequireAccess(ctx context.Context, typeID string, write bool) (contenttypes.Definition, bool, error) {
	for _, def := range h.contentTypes(ctx) {
		if def.ID != typeID {
			continue
		}
		perm := def.Permissions.For(write)
		if perm == "" {
			if write {
				perm = auth.PermissionContentWrite
			} else {
				perm = auth.PermissionContentRead
			}
		}
		if principal := auth.PrincipalFromContext(ctx); len(principal.Scopes) > 0 {
			for _, s := range principal.Scopes {
				if s == auth.ScopeAdmin || s == "agent:admin" || s == perm {
					return def, true, nil
				}
			}
			return def, true, fmt.Errorf("insufficient agent permissions for %s: requires %s", typeID, perm)
		}
		if user := auth.UserFromContext(ctx); user != nil {
			if user.Active && (user.Role == auth.RoleAdmin || auth.Can(user, perm)) {
				return def, true, nil
			}
			return def, true, fmt.Errorf("insufficient user permissions for %s: requires %s", typeID, perm)
		}
		if h.cfg.RequireAuth {
			return def, true, fmt.Errorf("authentication required for %s", typeID)
		}
		return def, true, nil
	}
	return contenttypes.Definition{}, false, nil
}

func (h *Handler) requireTypeAccess(ctx context.Context, typeID string, write bool) error {
	_, _, err := h.lookupTypeAndRequireAccess(ctx, typeID, write)
	return err
}
