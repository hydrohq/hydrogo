package contenttypes

import (
	"encoding/json"
	"net/http"

	"github.com/hydrohq/hydrogo/internal/api"
)

const maxPublicBodyBytes = 1 << 20 // 1MB

func (p PublicAPI) Create(w http.ResponseWriter, r *http.Request) {
	p = p.forRequest(r)
	typeID := r.PathValue("type")
	definition, ok := p.definition(typeID)
	if !ok {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	principal := p.principal(r)
	rule := ""
	if definition.AccessRules != nil {
		rule = definition.AccessRules.Create
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxPublicBodyBytes)
	var payload map[string]any
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&payload); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid JSON payload", nil)
		return
	}
	if payload == nil {
		payload = make(map[string]any)
	}
	for _, field := range definition.Fields {
		if field.WritePermission != "" {
			if _, present := payload[field.ID]; present {
				api.WriteError(w, r, http.StatusForbidden, "forbidden", map[string]string{field.ID: "forbidden"})
				return
			}
		}
	}

	allowed, err := EvaluateRule(rule, principal, payload, false)
	if err != nil || !allowed {
		if principal.Anonymous {
			api.WriteError(w, r, http.StatusUnauthorized, "authentication required", nil)
		} else {
			api.WriteError(w, r, http.StatusForbidden, "create not allowed by access rules", nil)
		}
		return
	}

	// A drafts type starts as a draft whatever the caller sends: only the admin workflow publishes, so a public
	// create can never skip moderation by posting status=published.
	if definition.Drafts {
		payload[StatusField] = StatusDraft
	}
	// An owner field is the signed-in member's own e-mail, never a client-supplied value (otherwise a record could
	// be planted in someone else's ?mine=1 list). Anonymous creates carry no owner.
	if definition.OwnerField != "" {
		if principal.IsMember && principal.Email != "" {
			payload[definition.OwnerField] = principal.Email
		} else {
			delete(payload, definition.OwnerField)
		}
	}

	key, err := calendarWriteKey(r, definition, payload)
	if err != nil {
		writeCalendarKeyError(w, r, err)
		return
	}
	tenantID := requestTenantID(r.Context())
	fingerprint := ""
	if key != "" {
		unlock := p.locks().Lock("idempotency:" + tenantID + ":" + typeID + ":" + key)
		defer unlock()
		fingerprint = idempotencyFingerprint("", payload)
		if stored, status, storedFingerprint, ok := p.idempotency().Get(tenantID, typeID, key); ok {
			if storedFingerprint != fingerprint {
				api.WriteErrorCode(w, r, http.StatusConflict, "idempotency_conflict", "this Idempotency-Key was used for a different request", nil)
				return
			}
			api.WriteData(w, status, stored, nil)
			return
		}
	}

	record, err := p.Service.CreateRecord(r.Context(), typeID, payload)
	if err != nil {
		schema, _ := definition.Schema()
		writeServiceError(w, r, err, schema)
		return
	}
	if key != "" {
		p.idempotency().Put(tenantID, typeID, key, fingerprint, p.present(typeID, "", record), http.StatusCreated)
	}

	if definition.Realtime && p.Hub != nil {
		p.dispatchRealtime(r.Context(), typeID, "create", record)
	}

	api.WriteData(w, http.StatusCreated, p.present(typeID, "", record), nil)
}

func (p PublicAPI) Update(w http.ResponseWriter, r *http.Request) {
	p = p.forRequest(r)
	typeID := r.PathValue("type")
	id := r.PathValue("id")
	definition, ok := p.definition(typeID)
	if !ok {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	principal := p.principal(r)
	rule := ""
	if definition.AccessRules != nil {
		rule = definition.AccessRules.Update
	}

	stored, err := p.Service.GetRecord(r.Context(), typeID, id)
	if err != nil {
		schema, _ := definition.Schema()
		writeServiceError(w, r, err, schema)
		return
	}

	// Check update rule on existing stored record
	allowed, err := EvaluateRule(rule, principal, stored.Data, false)
	if err != nil || !allowed {
		if principal.Anonymous {
			api.WriteError(w, r, http.StatusUnauthorized, "authentication required", nil)
		} else {
			api.WriteError(w, r, http.StatusForbidden, "update not allowed by access rules", nil)
		}
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxPublicBodyBytes)
	var payload map[string]any
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&payload); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid JSON payload", nil)
		return
	}
	if payload == nil {
		payload = make(map[string]any)
	}
	for _, field := range definition.Fields {
		if field.WritePermission != "" {
			if _, present := payload[field.ID]; present {
				api.WriteError(w, r, http.StatusForbidden, "forbidden", map[string]string{field.ID: "forbidden"})
				return
			}
		}
	}

	// Check update rule on resulting proposed state
	merged := make(map[string]any, len(stored.Data)+len(payload))
	for k, v := range stored.Data {
		merged[k] = v
	}
	for k, v := range payload {
		merged[k] = v
	}
	// Preserve moderation status and owner on public updates so callers cannot
	// self-publish drafts or reassign ownership.
	if definition.Drafts {
		if prev, ok := stored.Data[StatusField]; ok {
			merged[StatusField] = prev
		} else {
			merged[StatusField] = StatusDraft
		}
	}
	if definition.OwnerField != "" {
		if prev, ok := stored.Data[definition.OwnerField]; ok {
			merged[definition.OwnerField] = prev
		} else {
			delete(merged, definition.OwnerField)
		}
	}
	allowed, err = EvaluateRule(rule, principal, merged, false)
	if err != nil || !allowed {
		api.WriteError(w, r, http.StatusForbidden, "updated record violates access rules", nil)
		return
	}

	key, err := calendarWriteKey(r, definition, merged)
	if err != nil {
		writeCalendarKeyError(w, r, err)
		return
	}
	tenantID := requestTenantID(r.Context())
	fingerprint := ""
	if key != "" {
		unlock := p.locks().Lock("idempotency:" + tenantID + ":" + typeID + ":" + key)
		defer unlock()
		fingerprint = idempotencyFingerprint(id, payload)
		if stored, status, storedFingerprint, ok := p.idempotency().Get(tenantID, typeID, key); ok {
			if storedFingerprint != fingerprint {
				api.WriteErrorCode(w, r, http.StatusConflict, "idempotency_conflict", "this Idempotency-Key was used for a different request", nil)
				return
			}
			api.WriteData(w, status, stored, nil)
			return
		}
	}

	schema, _ := definition.Schema()
	merged = toStorage(schema, merged)
	expectedVersion := stored.Version
	if v, ok := payload["version"].(float64); ok && int(v) > 0 {
		expectedVersion = int(v)
	}
	record, err := p.Service.UpdateRecordVersion(r.Context(), typeID, id, merged, expectedVersion)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	if key != "" {
		p.idempotency().Put(tenantID, typeID, key, fingerprint, p.present(typeID, "", record), http.StatusOK)
	}

	if definition.Realtime && p.Hub != nil {
		p.dispatchRealtime(r.Context(), typeID, "update", record)
	}

	api.WriteData(w, http.StatusOK, p.present(typeID, "", record), nil)
}

func (p PublicAPI) Delete(w http.ResponseWriter, r *http.Request) {
	p = p.forRequest(r)
	typeID := r.PathValue("type")
	id := r.PathValue("id")
	definition, ok := p.definition(typeID)
	if !ok {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	principal := p.principal(r)
	rule := ""
	if definition.AccessRules != nil {
		rule = definition.AccessRules.Delete
	}

	stored, err := p.Service.GetRecord(r.Context(), typeID, id)
	if err != nil {
		schema, _ := definition.Schema()
		writeServiceError(w, r, err, schema)
		return
	}

	allowed, err := EvaluateRule(rule, principal, stored.Data, false)
	if err != nil || !allowed {
		if principal.Anonymous {
			api.WriteError(w, r, http.StatusUnauthorized, "authentication required", nil)
		} else {
			api.WriteError(w, r, http.StatusForbidden, "delete not allowed by access rules", nil)
		}
		return
	}

	if err := p.Service.DeleteRecord(r.Context(), typeID, id); err != nil {
		schema, _ := definition.Schema()
		writeServiceError(w, r, err, schema)
		return
	}

	if definition.Realtime && p.Hub != nil {
		p.dispatchRealtime(r.Context(), typeID, "delete", stored)
	}

	api.WriteData(w, http.StatusOK, map[string]any{"id": id, "deleted": true}, nil)
}
