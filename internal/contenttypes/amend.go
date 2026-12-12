package contenttypes

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// amend cancels a locked/approved record and clones it into a linked draft
// with an incremented "-vN" document number suffix and amended_from pointer.
func (a AdminAPI) amend(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Version int `json:"version"`
	}
	if r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0 {
		if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
			return
		}
	}
	r = a.withActor(r)
	can := func(permission string) bool { return a.Can != nil && a.Can(r, permission) }
	id := r.PathValue("id")
	schema, _ := a.Service.GetSchema(r.Context(), definition.ID)
	if definition.States == nil || definition.States.Amend == nil {
		writeServiceError(w, r, collections.ErrNoAmend, schema)
		return
	}

	var sourceStatus string
	var sourceVersion int
	var sourceNumber string
	numField := amendNumberField(schema, definition.States.Amend)
	if current, err := a.Service.GetRecord(r.Context(), definition.ID, id); err == nil {
		sourceStatus, _ = current.Data[definition.States.Field].(string)
		sourceVersion = current.Version
		if numField != "" {
			sourceNumber, _ = current.Data[numField].(string)
		}
		if len(definition.Hooks) > 0 {
			if !a.hookGuard(w, r, definition, HookEvent{
				On:     "amend",
				ID:     id,
				From:   sourceStatus,
				To:     definition.States.Amend.CancelState,
				Fields: current.Data,
			}) {
				return
			}
		}
	}

	result, err := a.Service.Amend(r.Context(), definition.ID, id, input.Version, can)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}

	if a.Audit != nil {
		afField := definition.States.Amend.AmendedFromField
		if afField == "" {
			afField = "amended_from"
		}
		cancelledStatus, _ := result.Cancelled.Data[definition.States.Field].(string)
		amendedStatus, _ := result.Amended.Data[definition.States.Field].(string)
		var amendedNumber string
		if numField != "" {
			amendedNumber, _ = result.Amended.Data[numField].(string)
		}
		beforeJSON, _ := json.Marshal(map[string]any{
			"source_id":      id,
			"source_version": sourceVersion,
			"source_status":  sourceStatus,
			"source_number":  sourceNumber,
		})
		afterJSON, _ := json.Marshal(map[string]any{
			"amended_id":        result.Amended.ID,
			"amended_from":      result.Amended.Data[afField],
			"amended_version":   result.Amended.Version,
			"amended_status":    amendedStatus,
			"amended_number":    amendedNumber,
			"cancelled_status":  cancelledStatus,
			"cancelled_version": result.Cancelled.Version,
			"actor":             collections.ActorFromContext(r.Context()),
			"amended_at":        time.Now().UTC().Format(time.RFC3339Nano),
		})
		if err := a.Audit.RecordDetails(r.Context(), "content.amend", definition.ID+"/"+result.Amended.ID, beforeJSON, afterJSON); err != nil {
			api.WriteError(w, r, http.StatusInternalServerError, "audit log failed", nil)
			return
		}
	}

	api.WriteData(w, http.StatusCreated, a.present(r, definition.ID, Flatten(result.Amended)), map[string]any{
		"cancelled": a.present(r, definition.ID, Flatten(result.Cancelled)),
	})
}

func amendNumberField(schema collections.Schema, amend *collections.AmendPolicy) string {
	if amend != nil && amend.NumberField != "" {
		return amend.NumberField
	}
	for _, field := range schema.Fields {
		if field.Sequence != nil {
			return field.ID
		}
	}
	return ""
}
