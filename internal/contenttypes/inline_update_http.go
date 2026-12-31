package contenttypes

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/router"
)

type patchRecordRequest struct {
	Fields  map[string]any `json:"fields"`
	Version int            `json:"version,omitempty"`
}

func (a AdminAPI) patchRoutes(record string) []router.Route {
	return []router.Route{
		{
			Pattern: "PATCH " + record,
			Access:  router.Protected,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.forRequest(r).patchRecord(w, r)
			}),
		},
	}
}

func (a AdminAPI) patchRecord(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input patchRecordRequest
	if !api.DecodeJSON(w, r, &input, maxBodyBytes) {
		return
	}
	if status, msg, fields := a.validateBulkEditableFields(r, definition, input.Fields); status != 0 {
		api.WriteError(w, r, status, msg, fields)
		return
	}
	schema, err := a.Service.GetSchema(r.Context(), definition.ID)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	id := r.PathValue("id")
	key, err := idempotencyKey(r, map[string]any{})
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid idempotency key", nil)
		return
	}
	if key == "" && definition.calendarView() != nil {
		api.WriteErrorCode(w, r, http.StatusBadRequest, "idempotency_key_required", "a calendar write requires an Idempotency-Key header or a payload idempotency_key", nil)
		return
	}
	if key != "" {
		tenantID := requestTenant(r)
		unlock := a.locks().Lock("idempotency:" + tenantID + ":" + definition.ID + ":" + key)
		defer unlock()
		fpPayload := map[string]any{"fields": input.Fields, "version": input.Version}
		fingerprint := idempotencyFingerprint("PATCH:"+id, fpPayload)
		if record, storedStatus, storedFingerprint, hit := a.idempotency().Get(tenantID, definition.ID, key); hit {
			if storedFingerprint != fingerprint {
				api.WriteErrorCode(w, r, http.StatusConflict, "idempotency_conflict", "this Idempotency-Key was used for a different request", nil)
				return
			}
			api.WriteData(w, storedStatus, a.present(r, definition.ID, record), nil)
			return
		}
		presented, status, pErr := a.applyPatch(w, r, definition, schema, id, input)
		if pErr != nil {
			return
		}
		a.idempotency().Put(tenantID, definition.ID, key, fingerprint, presented, status)
		api.WriteData(w, status, presented, nil)
		return
	}
	presented, status, pErr := a.applyPatch(w, r, definition, schema, id, input)
	if pErr != nil {
		return
	}
	api.WriteData(w, status, presented, nil)
}

func (a AdminAPI) applyPatch(w http.ResponseWriter, r *http.Request, definition Definition, schema collections.Schema, id string, input patchRecordRequest) (map[string]any, int, error) {
	r = a.withActor(r)
	normalized := toStorage(schema, input.Fields)

	// Load once outside the transaction only for outbound hook guard if configured.
	if len(definition.Hooks) > 0 {
		existing, err := a.Service.GetRecord(r.Context(), definition.ID, id)
		if err != nil {
			writeServiceError(w, r, err, schema)
			return nil, 0, err
		}
		preview := maps.Clone(existing.Data)
		if preview == nil {
			preview = make(map[string]any)
		}
		for k, v := range input.Fields {
			if v == nil || v == "" {
				delete(preview, k)
			} else if nv, ok := normalized[k]; ok {
				preview[k] = nv
			} else {
				preview[k] = v
			}
		}
		if !a.hookGuard(w, r, definition, HookEvent{On: "update", ID: id, Fields: preview}) {
			return nil, 0, errPatchAborted
		}
	}

	var (
		updated     collections.Record
		auditBefore map[string]any
	)
	err := a.Service.InTransaction(r.Context(), func(tx collections.Service) error {
		stored, gErr := tx.GetRecord(r.Context(), definition.ID, id)
		if gErr != nil {
			return gErr
		}
		if subject, restricted := a.restriction(r, definition); restricted {
			owner, _ := stored.Data[definition.Access.Owner].(string)
			if subject == "" || owner != subject {
				return collections.ErrRecordNotFound
			}
		}
		if input.Version > 0 && stored.Version != input.Version {
			return collections.ErrVersionConflict
		}
		if definition.RequireVersion && input.Version < 1 {
			return collections.ErrVersionConflict
		}
		auditBefore = stored.Data
		merged := maps.Clone(stored.Data)
		if merged == nil {
			merged = make(map[string]any)
		}
		for k, raw := range input.Fields {
			if raw == nil {
				delete(merged, k)
				continue
			}
			if str, isStr := raw.(string); isStr && str == "" {
				delete(merged, k)
				continue
			}
			if nv, ok := normalized[k]; ok {
				merged[k] = nv
			} else {
				merged[k] = raw
			}
		}
		txAPI := a
		txAPI.Service = tx
		if pErr := txAPI.guardPeriod(r, definition, id, merged); pErr != nil {
			return pErr
		}
		if _, lErr := txAPI.checkLineWritePermissions(r, definition, id, merged); lErr != nil {
			return lErr
		}
		if roErr := a.checkConditionalReadOnly(r, definition, stored.Data, merged); roErr != nil {
			return roErr
		}
		if subject, restricted := a.restriction(r, definition); restricted {
			merged[definition.Access.Owner] = subject
		}
		rec, uErr := tx.UpdateRecordVersion(r.Context(), definition.ID, id, merged, stored.Version)
		if uErr != nil {
			return uErr
		}
		updated = rec
		return nil
	})
	if err != nil {
		if errors.Is(err, errFieldWriteForbidden) {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return nil, 0, err
		}
		a.writeRecordError(w, r, err, schema)
		return nil, 0, err
	}

	if !definition.Revisions {
		a.recordContentAudit(r, "content.update", definition.ID, id, auditBefore, updated.Data)
		if a.Audit != nil {
			afterJSON, _ := json.Marshal(map[string]any{
				"fields": input.Fields,
				"actor":  collections.ActorFromContext(r.Context()),
				"at":     time.Now().UTC().Format(time.RFC3339Nano),
			})
			_ = a.Audit.RecordDetails(r.Context(), "content.patch", definition.ID+"/"+id, nil, afterJSON)
		}
	}

	presented := a.present(r, definition.ID, Flatten(updated))
	if expand, expErr := a.expansion(r).parse(r.URL.Query(), definition); expErr == nil && len(expand) > 0 {
		if expanded, loadErr := a.expansion(r).load(r.Context(), expand, []collections.Record{updated}); loadErr == nil {
			if related, ok := expanded[updated.ID]; ok {
				presented["expanded"] = related
			}
		}
	}
	return presented, http.StatusOK, nil
}

var errPatchAborted = errors.New("patch aborted")
