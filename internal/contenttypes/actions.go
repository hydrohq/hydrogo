package contenttypes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

// Action is one button a type declares. Two forms share the YAML `actions:`
// list: a link (label + href, rendered by the admin, unchanged) and a
// declarative action (id + scope + target + inputs) that the server executes.
//
//	actions:
//	  - {label: "Open on site", href: "/blog/{slug}"}
//	  - id: approve
//	    label: Approve
//	    scope: record
//	    permission: order.approve
//	    when: "status == 'draft'"
//	    workflow: order_approved
//	    inputs:
//	      - {id: comment, label: Comment, kind: text, required: true, max_length: 500}
//	  - id: archive
//	    label: Archive selection
//	    scope: bulk
//	    handler: orders.archive
type Action struct {
	Label    string            `json:"label" yaml:"label"`
	Labels   map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Href     string            `json:"href,omitempty" yaml:"href,omitempty"`
	CopyText string            `json:"copy_text,omitempty" yaml:"copy_text,omitempty"`
	Style    string            `json:"style,omitempty" yaml:"style,omitempty"`

	ID         string                     `json:"id,omitempty" yaml:"id,omitempty"`
	Scope      collections.ActionScope    `json:"scope,omitempty" yaml:"scope,omitempty"`
	Permission string                     `json:"permission,omitempty" yaml:"permission,omitempty"`
	When       string                     `json:"when,omitempty" yaml:"when,omitempty"`
	Workflow   string                     `json:"workflow,omitempty" yaml:"workflow,omitempty"`
	Handler    string                     `json:"handler,omitempty" yaml:"handler,omitempty"`
	Confirm    *collections.ConfirmPrompt `json:"confirm,omitempty" yaml:"confirm,omitempty"`
	Inputs     []collections.ActionInput  `json:"inputs,omitempty" yaml:"inputs,omitempty"`
}

// declarative reports whether the entry is executed by the server rather than
// rendered as a link.
func (a Action) declarative() bool { return strings.TrimSpace(a.Href) == "" }

// ActionRunner starts the target of a declarative action: the named workflow
// or the registered Go action. It is wired by the app; nil refuses every
// execution, so an unwired server never runs an action by accident.
type ActionRunner interface {
	RunAction(ctx context.Context, workflow, handler string, payload map[string]any) (map[string]any, error)
}

// IdempotencyRecord is one stored action result.
type IdempotencyRecord struct {
	Fingerprint string
	Result      json.RawMessage
	ExpiresAt   time.Time
}

// ActionIdempotency remembers completed actions by Idempotency-Key so a
// retried request returns the first result instead of running the action
// twice. Do runs fn at most once for a key: a repeat with the same payload
// replays the stored result, concurrent callers wait for the first and replay
// it, and a key reused for a different payload is refused.
type ActionIdempotency interface {
	Do(key, fingerprint string, fn func() (json.RawMessage, error)) (json.RawMessage, bool, error)
}

// validateActions keeps the two action forms from mixing.
func (d Definition) validateActions() error {
	if len(d.Actions) > collections.MaxActions {
		return fmt.Errorf("%w: a type may declare at most %d actions", ErrInvalidDefinition, collections.MaxActions)
	}
	for _, action := range d.Actions {
		if err := collections.ValidateActionStyle(action.Style); err != nil {
			return fmt.Errorf("%w: action %q %v", ErrInvalidDefinition, action.Label, err)
		}
		if err := collections.ValidateLocaleMap("action.labels", action.Labels, 128); err != nil {
			return fmt.Errorf("%w: action %q %v", ErrInvalidDefinition, action.Label, err)
		}
		if !action.declarative() {
			if action.ID != "" || action.Scope != "" || action.Permission != "" || action.When != "" || action.Workflow != "" || action.Handler != "" || len(action.Inputs) > 0 || action.Confirm != nil {
				return fmt.Errorf("%w: action %q is a link and cannot run anything", ErrInvalidDefinition, action.Label)
			}
			if !strings.HasPrefix(action.Href, "/") || strings.HasPrefix(action.Href, "//") {
				return fmt.Errorf("%w: action %q needs an internal href", ErrInvalidDefinition, action.Label)
			}
			continue
		}
		if action.CopyText != "" {
			return fmt.Errorf("%w: action %q is declarative and cannot copy text", ErrInvalidDefinition, action.Label)
		}
		if err := action.Confirm.Validate(); err != nil {
			return fmt.Errorf("%w: action %q %v", ErrInvalidDefinition, action.Label, err)
		}
	}
	return nil
}

// declarativeActions converts the executable actions to the storage schema.
func (d Definition) declarativeActions() []collections.Action {
	var actions []collections.Action
	for _, action := range d.Actions {
		if !action.declarative() {
			continue
		}
		actions = append(actions, collections.Action{
			ID: action.ID, Label: action.Label, Labels: cloneStringMap(action.Labels), Scope: action.Scope, Permission: action.Permission,
			When: action.When, Workflow: action.Workflow, Handler: action.Handler, Style: strings.TrimSpace(action.Style),
			Confirm: action.Confirm, Inputs: action.Inputs,
		})
	}
	return actions
}

// linkActions returns the entries the admin renders as buttons.
func (d Definition) linkActions() []adminstudio.Action {
	var actions []adminstudio.Action
	for _, action := range d.Actions {
		if action.declarative() {
			continue
		}
		actions = append(actions, adminstudio.Action{Label: action.Label, Href: action.Href, CopyText: action.CopyText})
	}
	return actions
}

// actionRequest is the body of a single or bulk action call.
type actionRequest struct {
	Inputs   map[string]any `json:"inputs"`
	Version  int            `json:"version"`
	Versions map[string]int `json:"versions"`
	IDs      []string       `json:"ids"`
}

type actionResult struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Version int    `json:"version,omitempty"`
}

type actionResponse struct {
	Action   string         `json:"action"`
	Scope    string         `json:"scope"`
	Replayed bool           `json:"replayed"`
	Results  []actionResult `json:"results"`
	Output   map[string]any `json:"output,omitempty"`
}

var (
	errActionBody      = errors.New("invalid action request")
	errActionSelection = fmt.Errorf("the action needs 1 to %d record ids", maxBulkActions)
	// ErrActionIdempotencyUnavailable means the header was sent but no store
	// is configured, so the request cannot be made idempotent.
	ErrActionIdempotencyUnavailable = errors.New("idempotency is not available")
	// ErrActionIdempotencyMismatch means one key was reused for a different
	// selection or payload.
	ErrActionIdempotencyMismatch = errors.New("idempotency key was already used for another request")
)

const (
	maxBulkActions  = 100
	maxActionRun    = 30 * time.Second
	idempotencyTTL  = 24 * time.Hour
	actionKeyLength = 128
	// BulkActionPath is where bulk declarative actions are mounted. It sits
	// beside AdminAPIPath because a path under it would be ambiguous with
	// the per-record routes in the standard route matcher.
	BulkActionPath = "/api/v1/admin/content-bulk-actions"
)

var idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// action runs a record-scoped declarative action on the record in the path.
func (a AdminAPI) action(w http.ResponseWriter, r *http.Request) {
	a.runAction(w, r, false)
}

// actions runs a bulk declarative action on the caller's selection.
func (a AdminAPI) actions(w http.ResponseWriter, r *http.Request) {
	a.runAction(w, r, true)
}

func (a AdminAPI) runAction(w http.ResponseWriter, r *http.Request, bulk bool) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input actionRequest
	if !api.DecodeJSON(w, r, &input, maxBodyBytes) {
		return
	}
	schema, err := a.Service.GetSchema(r.Context(), definition.ID)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	action, found := schema.ActionByID(r.PathValue("action"))
	if !found {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	if bulk != (action.Scope == collections.ActionScopeBulk) {
		api.WriteError(w, r, http.StatusBadRequest, "this action cannot run on that selection", nil)
		return
	}
	// Inputs are validated before any record is read or any side effect runs.
	inputs, err := action.ValidateInputs(input.Inputs)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	ids, err := a.actionIDs(r, bulk, input)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	if !a.actionAllowed(r, definition, action) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	key, fingerprint, err := a.idempotencyKey(r, definition, action, ids, inputs, input)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	if a.ActionRunner == nil {
		api.WriteError(w, r, http.StatusNotImplemented, "actions are not available with this runtime", nil)
		return
	}
	var (
		records  []collections.Record
		response actionResponse
	)
	execute := func() (actionResponse, error) {
		var results []actionResult
		var recErr error
		records, results, recErr = a.actionRecords(r, definition, schema, action, ids, input, bulk)
		if recErr != nil {
			return actionResponse{}, recErr
		}
		resp := actionResponse{Action: action.ID, Scope: string(action.Scope), Results: results}
		payload := map[string]any{
			"type": definition.ID, "action": action.ID, "scope": string(action.Scope),
			"inputs": inputs, "actor": a.actor(r),
		}
		if bulk {
			payload["record_ids"] = ids
		} else {
			payload["record_id"] = ids[0]
			payload["version"] = records[0].Version
		}
		ctx, cancel := context.WithTimeout(r.Context(), maxActionRun)
		defer cancel()
		output, runErr := a.ActionRunner.RunAction(ctx, action.Workflow, action.Handler, payload)
		if runErr != nil {
			return actionResponse{}, &actionRunError{err: runErr}
		}
		resp.Output = output
		return resp, nil
	}
	if key == "" {
		response, err = execute()
	} else {
		var encoded json.RawMessage
		var replayed bool
		encoded, replayed, err = a.Idempotency.Do(key, fingerprint, func() (json.RawMessage, error) {
			done, runErr := execute()
			if runErr != nil {
				return nil, runErr
			}
			return json.Marshal(done)
		})
		if err == nil {
			if err = json.Unmarshal(encoded, &response); err == nil {
				response.Replayed = replayed
			}
		}
	}
	if err != nil {
		if errors.Is(err, ErrActionIdempotencyMismatch) {
			writeServiceError(w, r, err, schema)
			return
		}
		var runErr *actionRunError
		if errors.As(err, &runErr) {
			api.WriteError(w, r, http.StatusBadGateway, "the action failed", map[string]string{"_action": runErr.err.Error()})
			return
		}
		writeServiceError(w, r, err, schema)
		return
	}
	if !response.Replayed && !definition.Revisions {
		for _, before := range records {
			var after map[string]any
			if updated, getErr := a.Service.GetRecord(r.Context(), definition.ID, before.ID); getErr == nil {
				after = updated.Data
			} else {
				after = before.Data
			}
			a.recordContentAudit(r, "content.action", definition.ID, before.ID, before.Data, after)
		}
	}
	api.WriteData(w, http.StatusOK, response, nil)
}

type actionRunError struct {
	err error
}

func (e *actionRunError) Error() string { return e.err.Error() }
func (e *actionRunError) Unwrap() error { return e.err }

// actionAllowed decides whether the caller may run the action. An action
// without its own permission keeps the type's write permission, which resolve
// already checked.
func (a AdminAPI) actionAllowed(r *http.Request, definition Definition, action collections.Action) bool {
	if action.Permission == "" {
		return true
	}
	return a.Can != nil && a.Can(r, action.Permission)
}

// actionIDs reads and bounds the record selection.
func (a AdminAPI) actionIDs(r *http.Request, bulk bool, input actionRequest) ([]string, error) {
	if !bulk {
		id := r.PathValue("id")
		if id == "" {
			return nil, collections.ErrRecordNotFound
		}
		return []string{id}, nil
	}
	if len(input.IDs) == 0 || len(input.IDs) > maxBulkActions {
		return nil, errActionSelection
	}
	seen := make(map[string]struct{}, len(input.IDs))
	unique := make([]string, 0, len(input.IDs))
	for _, id := range input.IDs {
		if strings.TrimSpace(id) == "" || len(id) > 64 {
			return nil, errActionSelection
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	return unique, nil
}

// actionRecords loads the selection and refuses the whole call before any side
// effect when a record is missing, outside the caller's tenant/owner scope,
// behind a closed period, fails the action's condition or has moved on since
// the caller read it.
func (a AdminAPI) actionRecords(r *http.Request, definition Definition, schema collections.Schema, action collections.Action, ids []string, input actionRequest, bulk bool) ([]collections.Record, []actionResult, error) {
	records := make([]collections.Record, 0, len(ids))
	results := make([]actionResult, 0, len(ids))
	subject, restricted := a.restriction(r, definition)
	for _, id := range ids {
		if restricted && !a.owns(r.Context(), definition, subject, id) {
			return nil, nil, collections.ErrRecordNotFound
		}
		if err := a.guardPeriod(r, definition, id, nil); err != nil {
			return nil, nil, err
		}
		record, err := a.Service.GetRecord(r.Context(), definition.ID, id)
		if err != nil {
			return nil, nil, err
		}
		if _, err := action.ActionHolds(record.Data); err != nil {
			return nil, nil, err
		}
		expected := input.Version
		if bulk {
			if version, ok := input.Versions[id]; ok {
				expected = version
			}
		}
		if expected < 0 {
			return nil, nil, errActionBody
		}
		if expected > 0 && record.Version != expected {
			return nil, nil, collections.ErrVersionConflict
		}
		records = append(records, record)
		results = append(results, actionResult{ID: id, Status: "executed", Version: record.Version})
	}
	return records, results, nil
}

// idempotencyKey resolves the Idempotency-Key header to a store key and the
// fingerprint a retry must repeat. It returns an empty key when the header is
// absent.
func (a AdminAPI) idempotencyKey(r *http.Request, definition Definition, action collections.Action, ids []string, inputs map[string]any, body actionRequest) (string, string, error) {
	header := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if header == "" {
		return "", "", nil
	}
	if !idempotencyKeyPattern.MatchString(header) || len(header) > actionKeyLength {
		return "", "", errActionBody
	}
	if a.Idempotency == nil {
		return "", "", ErrActionIdempotencyUnavailable
	}
	fingerprint, err := actionFingerprint(ids, inputs, body)
	if err != nil {
		return "", "", errActionBody
	}
	tenantID := ""
	if scope, err := tenant.FromContext(r.Context()); err == nil {
		tenantID = scope.TenantID
	}
	return strings.Join([]string{tenantID, definition.ID, action.ID, header}, "|"), fingerprint, nil
}

// actionFingerprint hashes the parts a retry must repeat exactly.
func actionFingerprint(ids []string, inputs map[string]any, body actionRequest) (string, error) {
	versions := make(map[string]int, len(body.Versions))
	for id, version := range body.Versions {
		versions[id] = version
	}
	payload := map[string]any{
		"ids": ids, "inputs": inputs, "version": body.Version, "versions": versions,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// actor names the caller for the action payload.
func (a AdminAPI) actor(r *http.Request) string {
	if a.Actor != nil {
		return a.Actor(r)
	}
	if a.Subject != nil {
		return a.Subject(r)
	}
	return ""
}

func (d Definition) adminActions() (recordActions, bulkActions []adminstudio.Action) {
	for _, action := range d.Actions {
		if !action.declarative() {
			recordActions = append(recordActions, adminstudio.Action{
				Label:    action.Label,
				Labels:   cloneStringMap(action.Labels),
				Href:     action.Href,
				CopyText: action.CopyText,
				Style:    strings.TrimSpace(action.Style),
			})
			continue
		}
		mapped := adminstudio.Action{
			ID:         action.ID,
			Label:      action.Label,
			Labels:     cloneStringMap(action.Labels),
			Scope:      string(action.Scope),
			Permission: action.Permission,
			When:       action.When,
			Style:      strings.TrimSpace(action.Style),
			Confirm:    toAdminConfirm(action.Confirm),
			Inputs:     toAdminActionInputs(action.Inputs),
		}
		if action.Scope == collections.ActionScopeBulk {
			bulkActions = append(bulkActions, mapped)
		} else {
			recordActions = append(recordActions, mapped)
		}
	}
	return recordActions, bulkActions
}

func toAdminActionInputs(inputs []collections.ActionInput) []adminstudio.ActionInput {
	if len(inputs) == 0 {
		return nil
	}
	out := make([]adminstudio.ActionInput, 0, len(inputs))
	for _, inp := range inputs {
		out = append(out, adminstudio.ActionInput{
			ID:        inp.ID,
			Label:     inp.Label,
			Kind:      string(inp.Kind),
			Required:  inp.Required,
			Options:   append([]string(nil), inp.Options...),
			Min:       inp.Min,
			Max:       inp.Max,
			MaxLength: inp.MaxLength,
		})
	}
	return out
}
