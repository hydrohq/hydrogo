package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

type workflowSummaryDTO struct {
	ID                    string                      `json:"id"`
	Name                  string                      `json:"name,omitempty"`
	Description           string                      `json:"description,omitempty"`
	Enabled               bool                        `json:"enabled"`
	Source                string                      `json:"source"`
	ReadOnly              bool                        `json:"read_only"`
	Trigger               workflows.Trigger           `json:"trigger"`
	Steps                 []workflows.Step            `json:"steps"`
	DraftVersion          int                         `json:"draft_version"`
	PublishedVersion      int                         `json:"published_version"`
	HasUnpublishedChanges bool                        `json:"has_unpublished_changes"`
	Issues                []workflows.ValidationIssue `json:"issues"`
	IssuesCount           int                         `json:"issues_count"`
	UpdatedAt             *time.Time                  `json:"updated_at,omitempty"`
	PublishedAt           *time.Time                  `json:"published_at,omitempty"`
}

type workflowDetailDTO struct {
	Workflow              workflowSummaryDTO            `json:"workflow"`
	Draft                 workflows.Definition          `json:"draft"`
	Published             *workflows.Definition         `json:"published,omitempty"`
	Versions              []workflows.DefinitionVersion `json:"versions"`
	Issues                []workflows.ValidationIssue   `json:"issues"`
	YAML                  string                        `json:"yaml"`
	HasUnpublishedChanges bool                          `json:"has_unpublished_changes"`
}

func workflowActorID(r *http.Request) string {
	if user := auth.UserFromContext(r.Context()); user != nil {
		if strings.TrimSpace(user.Email) != "" {
			return user.Email
		}
		return user.ID
	}
	return ""
}

func (a *serveApp) auditWorkflow(r *http.Request, action, target string) {
	if a != nil && a.auditRecorder != nil {
		_ = a.auditRecorder.Record(r.Context(), action, target)
	}
}

func summarizeYAMLDefinition(def workflows.Definition) workflowSummaryDTO {
	issues := workflows.ValidateGraph(def)
	if issues == nil {
		issues = []workflows.ValidationIssue{}
	}
	return workflowSummaryDTO{
		ID:                    def.ID,
		Name:                  def.Name,
		Description:           def.Description,
		Enabled:               def.IsEnabled(),
		Source:                "yaml",
		ReadOnly:              true,
		Trigger:               def.Trigger,
		Steps:                 def.Steps,
		DraftVersion:          1,
		PublishedVersion:      1,
		HasUnpublishedChanges: false,
		Issues:                issues,
		IssuesCount:           len(issues),
	}
}

func summarizeStoredDefinition(stored workflows.StoredDefinition) workflowSummaryDTO {
	issues := workflows.ValidateGraph(stored.Draft)
	if issues == nil {
		issues = []workflows.ValidationIssue{}
	}
	updated := stored.UpdatedAt
	return workflowSummaryDTO{
		ID:                    stored.ID,
		Name:                  stored.Name,
		Description:           stored.Description,
		Enabled:               stored.Enabled,
		Source:                "db",
		ReadOnly:              false,
		Trigger:               stored.Draft.Trigger,
		Steps:                 stored.Draft.Steps,
		DraftVersion:          stored.DraftVersion,
		PublishedVersion:      stored.PublishedVersion,
		HasUnpublishedChanges: stored.HasUnpublishedChanges(),
		Issues:                issues,
		IssuesCount:           len(issues),
		UpdatedAt:             &updated,
		PublishedAt:           stored.PublishedAt,
	}
}

func buildWorkflowDetailDTO(stored workflows.StoredDefinition, versions []workflows.DefinitionVersion) workflowDetailDTO {
	summary := summarizeStoredDefinition(stored)
	if versions == nil {
		versions = []workflows.DefinitionVersion{}
	}
	yamlDef := stored.Draft
	enabledCopy := stored.Enabled
	yamlDef.Enabled = &enabledCopy
	yamlStr, _ := workflows.MarshalDefinitionYAML(yamlDef)
	return workflowDetailDTO{
		Workflow:              summary,
		Draft:                 stored.Draft,
		Published:             stored.Published,
		Versions:              versions,
		Issues:                summary.Issues,
		YAML:                  yamlStr,
		HasUnpublishedChanges: stored.HasUnpublishedChanges(),
	}
}

func buildYAMLDetailDTO(def workflows.Definition) workflowDetailDTO {
	summary := summarizeYAMLDefinition(def)
	yamlStr, _ := workflows.MarshalDefinitionYAML(def)
	pubCopy := def
	return workflowDetailDTO{
		Workflow:              summary,
		Draft:                 def,
		Published:             &pubCopy,
		Versions:              []workflows.DefinitionVersion{},
		Issues:                summary.Issues,
		YAML:                  yamlStr,
		HasUnpublishedChanges: false,
	}
}

func validationFieldsFromIssues(issues []workflows.ValidationIssue) map[string]string {
	fields := make(map[string]string, len(issues))
	for _, issue := range issues {
		key := strings.TrimSpace(issue.Field)
		if strings.TrimSpace(issue.StepID) != "" {
			if key != "" {
				key = issue.StepID + "." + key
			} else {
				key = issue.StepID
			}
		}
		if key == "" {
			key = "workflow"
		}
		fields[key] = issue.Message
	}
	return fields
}

func decodeDefinitionJSON(r *http.Request) (workflows.Definition, int, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, api.DefaultMaxBodyBytes+1))
	if err != nil {
		return workflows.Definition{}, 0, errors.New("could not read request body")
	}
	if int64(len(body)) > api.DefaultMaxBodyBytes {
		return workflows.Definition{}, 0, errWorkflowBodyTooLarge
	}
	var envelope struct {
		workflows.Definition
		Draft           *workflows.Definition `json:"draft"`
		ExpectedVersion int                   `json:"expected_version"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return workflows.Definition{}, 0, errors.New("invalid JSON request body")
	}
	def := envelope.Definition
	if envelope.Draft != nil {
		def = *envelope.Draft
	}
	return def, envelope.ExpectedVersion, nil
}

func (a *serveApp) isStaticWorkflow(id string) (workflows.Definition, bool) {
	trimmed := strings.TrimSpace(id)
	for _, def := range a.workflowDefs {
		if def.ID == trimmed {
			return def, true
		}
	}
	return workflows.Definition{}, false
}

func (a *serveApp) adminWorkflowsListHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	items := make([]workflowSummaryDTO, 0, len(a.workflowDefs))
	seen := make(map[string]struct{}, len(a.workflowDefs))
	for _, def := range a.workflowDefs {
		items = append(items, summarizeYAMLDefinition(def))
		seen[def.ID] = struct{}{}
	}
	dbDefs, err := a.workflowStore.ListDefinitions(r.Context())
	if err != nil {
		api.WriteInternalError(w, r, "could not list workflow definitions", err)
		return
	}
	for _, stored := range dbDefs {
		if _, shadowed := seen[stored.ID]; shadowed {
			continue
		}
		items = append(items, summarizeStoredDefinition(stored))
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].ID < items[j].ID
	})
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{"workflows": items}, nil)
}

func (a *serveApp) adminWorkflowCreateHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	def, _, err := decodeDefinitionJSON(r)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errWorkflowBodyTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		api.WriteError(w, r, status, err.Error(), nil)
		return
	}
	def.ID = strings.TrimSpace(def.ID)
	if def.ID == "runs" {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "workflow id \"runs\" is reserved", map[string]string{"id": "reserved workflow id"})
		return
	}
	if _, staticExists := a.isStaticWorkflow(def.ID); staticExists {
		api.WriteError(w, r, http.StatusConflict, "workflow id already exists as a YAML definition", nil)
		return
	}
	if len(def.Steps) == 0 {
		def.Steps = []workflows.Step{{ID: "step_1", Label: "Delay", Action: "delay", Duration: "1m"}}
	}
	stored, err := a.workflowStore.CreateDefinition(r.Context(), def, workflowActorID(r), time.Now().UTC())
	if err != nil {
		if errors.Is(err, workflows.ErrDefinitionConflict) {
			api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
			return
		}
		api.WriteError(w, r, http.StatusUnprocessableEntity, err.Error(), map[string]string{"id": err.Error()})
		return
	}
	a.auditWorkflow(r, "workflow.definition.create", stored.ID)
	api.WriteData(w, http.StatusCreated, buildWorkflowDetailDTO(stored, nil), nil)
}

func (a *serveApp) adminWorkflowGetHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "workflow id is required", nil)
		return
	}
	if staticDef, ok := a.isStaticWorkflow(id); ok {
		w.Header().Set("Cache-Control", "private, no-store")
		api.WriteData(w, http.StatusOK, buildYAMLDetailDTO(staticDef), nil)
		return
	}
	stored, err := a.workflowStore.GetDefinition(r.Context(), id)
	if err != nil {
		if errors.Is(err, workflows.ErrDefinitionNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "workflow definition not found", nil)
			return
		}
		api.WriteInternalError(w, r, "could not load workflow definition", err)
		return
	}
	versions, err := a.workflowStore.ListVersions(r.Context(), id, 50)
	if err != nil {
		api.WriteInternalError(w, r, "could not load workflow versions", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, buildWorkflowDetailDTO(stored, versions), nil)
}

func (a *serveApp) adminWorkflowUpdateDraftHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "workflow id is required", nil)
		return
	}
	if _, ok := a.isStaticWorkflow(id); ok {
		api.WriteError(w, r, http.StatusConflict, workflows.ErrDefinitionReadOnly.Error(), nil)
		return
	}
	def, expectedVersion, err := decodeDefinitionJSON(r)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errWorkflowBodyTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		api.WriteError(w, r, status, err.Error(), nil)
		return
	}
	stored, err := a.workflowStore.UpdateDraft(r.Context(), id, def, expectedVersion, workflowActorID(r), time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, workflows.ErrDefinitionNotFound):
			api.WriteError(w, r, http.StatusNotFound, "workflow definition not found", nil)
		case errors.Is(err, workflows.ErrDefinitionVersionConflict):
			api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
		default:
			api.WriteError(w, r, http.StatusUnprocessableEntity, err.Error(), nil)
		}
		return
	}
	versions, _ := a.workflowStore.ListVersions(r.Context(), id, 50)
	a.auditWorkflow(r, "workflow.definition.update_draft", id)
	api.WriteData(w, http.StatusOK, buildWorkflowDetailDTO(stored, versions), nil)
}

func (a *serveApp) adminWorkflowPublishHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "workflow id is required", nil)
		return
	}
	if _, ok := a.isStaticWorkflow(id); ok {
		api.WriteError(w, r, http.StatusConflict, workflows.ErrDefinitionReadOnly.Error(), nil)
		return
	}
	var body struct {
		ExpectedVersion int `json:"expected_version"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, api.DefaultMaxBodyBytes)).Decode(&body)

	stored, _, err := a.workflowStore.PublishDefinition(r.Context(), id, body.ExpectedVersion, workflowActorID(r), time.Now().UTC())
	if err != nil {
		var valErr *workflows.ValidationError
		switch {
		case errors.Is(err, workflows.ErrDefinitionNotFound):
			api.WriteError(w, r, http.StatusNotFound, "workflow definition not found", nil)
		case errors.Is(err, workflows.ErrDefinitionVersionConflict):
			api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
		case errors.As(err, &valErr):
			api.WriteError(w, r, http.StatusUnprocessableEntity, valErr.Error(), validationFieldsFromIssues(valErr.Issues))
		default:
			api.WriteError(w, r, http.StatusUnprocessableEntity, err.Error(), nil)
		}
		return
	}
	versions, _ := a.workflowStore.ListVersions(r.Context(), id, 50)
	a.auditWorkflow(r, "workflow.definition.publish", id)
	api.WriteData(w, http.StatusOK, buildWorkflowDetailDTO(stored, versions), nil)
}

func (a *serveApp) adminWorkflowToggleHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "workflow id is required", nil)
		return
	}
	if _, ok := a.isStaticWorkflow(id); ok {
		api.WriteError(w, r, http.StatusConflict, workflows.ErrDefinitionReadOnly.Error(), nil)
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, api.DefaultMaxBodyBytes)).Decode(&body); err != nil || body.Enabled == nil {
		api.WriteError(w, r, http.StatusBadRequest, "enabled boolean is required", nil)
		return
	}
	stored, err := a.workflowStore.SetEnabled(r.Context(), id, *body.Enabled, workflowActorID(r), time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, workflows.ErrDefinitionNotFound):
			api.WriteError(w, r, http.StatusNotFound, "workflow definition not found", nil)
		case errors.Is(err, workflows.ErrDefinitionNotPublished):
			api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
		default:
			api.WriteInternalError(w, r, "could not update workflow state", err)
		}
		return
	}
	versions, _ := a.workflowStore.ListVersions(r.Context(), id, 50)
	a.auditWorkflow(r, "workflow.definition.toggle", id)
	api.WriteData(w, http.StatusOK, buildWorkflowDetailDTO(stored, versions), nil)
}

func (a *serveApp) adminWorkflowRestoreVersionHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := a.isStaticWorkflow(id); ok {
		api.WriteError(w, r, http.StatusConflict, workflows.ErrDefinitionReadOnly.Error(), nil)
		return
	}
	verNum, err := strconv.Atoi(strings.TrimSpace(r.PathValue("version")))
	if err != nil || verNum <= 0 {
		api.WriteError(w, r, http.StatusBadRequest, "valid positive version is required", nil)
		return
	}
	stored, err := a.workflowStore.RestoreVersion(r.Context(), id, verNum, workflowActorID(r), time.Now().UTC())
	if err != nil {
		if errors.Is(err, workflows.ErrDefinitionNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "workflow version not found", nil)
			return
		}
		api.WriteInternalError(w, r, "could not restore workflow version", err)
		return
	}
	versions, _ := a.workflowStore.ListVersions(r.Context(), id, 50)
	a.auditWorkflow(r, "workflow.definition.restore", id)
	api.WriteData(w, http.StatusOK, buildWorkflowDetailDTO(stored, versions), nil)
}

func (a *serveApp) adminWorkflowDeleteHandler(w http.ResponseWriter, r *http.Request) {
	if !requireWorkflowAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := a.isStaticWorkflow(id); ok {
		api.WriteError(w, r, http.StatusConflict, workflows.ErrDefinitionReadOnly.Error(), nil)
		return
	}
	if err := a.workflowStore.DeleteDefinition(r.Context(), id); err != nil {
		if errors.Is(err, workflows.ErrDefinitionNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "workflow definition not found", nil)
			return
		}
		api.WriteInternalError(w, r, "could not delete workflow definition", err)
		return
	}
	a.auditWorkflow(r, "workflow.definition.delete", id)
	api.WriteData(w, http.StatusOK, map[string]any{"deleted": true, "id": id}, nil)
}
