package contenttypes

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/router"
)

const maxMergeSecondaries = 20

func (a AdminAPI) bulkMergeRoutes(base string) []router.Route {
	entries := []struct {
		pattern string
		handler func(AdminAPI, http.ResponseWriter, *http.Request)
	}{
		{"POST " + base + "/_bulk-update", AdminAPI.bulkUpdate},
		{"POST " + base + "/_merge", AdminAPI.mergeRecords},
	}
	routes := make([]router.Route, 0, len(entries))
	for _, entry := range entries {
		fn := entry.handler
		routes = append(routes, router.Route{
			Pattern: entry.pattern,
			Access:  router.Protected,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fn(a.forRequest(r), w, r)
			}),
		})
	}
	return routes
}

type bulkUpdateRequest struct {
	IDs      []string       `json:"ids"`
	Fields   map[string]any `json:"fields"`
	Versions map[string]int `json:"versions,omitempty"`
}

func (a AdminAPI) validateBulkEditableFields(r *http.Request, definition Definition, fields map[string]any) (int, string, map[string]string) {
	if len(fields) == 0 {
		return http.StatusBadRequest, "fields must contain at least one field", map[string]string{"fields": "required"}
	}
	byID := make(map[string]Field, len(definition.Fields))
	for _, f := range definition.Fields {
		byID[f.ID] = f
	}
	for k := range fields {
		if k == "id" || k == "version" || k == "created_at" || k == "updated_at" {
			return http.StatusBadRequest, "cannot edit system field " + k, map[string]string{k: "forbidden"}
		}
		f, ok := byID[k]
		if !ok {
			return http.StatusUnprocessableEntity, "unknown field " + k, map[string]string{k: "unknown"}
		}
		if isBulkServerManagedField(definition, f) {
			return http.StatusBadRequest, "cannot edit server-managed field " + k, map[string]string{k: "read_only"}
		}
		if (f.Permission != "" && (a.Can == nil || !a.Can(r, f.Permission))) || !a.fieldWritable(r, f) {
			return http.StatusForbidden, "forbidden to write field " + k, map[string]string{k: "forbidden"}
		}
	}
	return 0, "", nil
}

func (a AdminAPI) bulkUpdate(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input bulkUpdateRequest
	if !api.DecodeJSON(w, r, &input, maxBatchBodyBytes) {
		return
	}
	ids := dedupeStrings(input.IDs)
	if len(ids) == 0 || len(ids) > MaxBatchOperations {
		api.WriteError(w, r, http.StatusBadRequest, "bulk update needs 1 to 200 record ids", nil)
		return
	}
	if status, msg, fields := a.validateBulkEditableFields(r, definition, input.Fields); status != 0 {
		api.WriteError(w, r, status, msg, fields)
		return
	}
	r = a.withActor(r)
	schema, _ := a.Service.GetSchema(r.Context(), definition.ID)

	updated := make([]collections.Record, 0, len(ids))
	err := a.Service.InTransaction(r.Context(), func(tx collections.Service) error {
		for _, id := range ids {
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
			expectedVer := input.Versions[id]
			if expectedVer > 0 && stored.Version != expectedVer {
				return collections.ErrVersionConflict
			}
			if definition.RequireVersion && expectedVer < 1 {
				return collections.ErrVersionConflict
			}
			txAPI := a
			txAPI.Service = tx
			normalized := toStorage(schema, input.Fields)
			merged := maps.Clone(stored.Data)
			if merged == nil {
				merged = make(map[string]any)
			}
			for k, v := range input.Fields {
				if v == nil {
					delete(merged, k)
				} else if nv, ok := normalized[k]; ok {
					merged[k] = nv
				} else {
					merged[k] = v
				}
			}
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
			updated = append(updated, rec)
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errFieldWriteForbidden) {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return
		}
		writeServiceError(w, r, err, schema)
		return
	}

	if a.Audit != nil {
		afterJSON, _ := json.Marshal(map[string]any{
			"ids":    ids,
			"fields": input.Fields,
			"actor":  collections.ActorFromContext(r.Context()),
			"at":     time.Now().UTC().Format(time.RFC3339Nano),
		})
		_ = a.Audit.RecordDetails(r.Context(), "content.bulk_update", definition.ID, nil, afterJSON)
	}

	presented := make([]map[string]any, 0, len(updated))
	for _, rec := range updated {
		presented = append(presented, a.present(r, definition.ID, Flatten(rec)))
	}
	api.WriteData(w, http.StatusOK, presented, map[string]any{"updated": len(presented)})
}

type mergeRecordsRequest struct {
	PrimaryID      string         `json:"primary_id"`
	SecondaryIDs   []string       `json:"secondary_ids"`
	PrimaryVersion int            `json:"primary_version,omitempty"`
	Fields         map[string]any `json:"fields,omitempty"`
}

func (a AdminAPI) mergeRecords(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input mergeRecordsRequest
	if !api.DecodeJSON(w, r, &input, maxBatchBodyBytes) {
		return
	}
	primaryID := strings.TrimSpace(input.PrimaryID)
	secondaryIDs := dedupeStrings(input.SecondaryIDs)
	if primaryID == "" {
		api.WriteError(w, r, http.StatusBadRequest, "primary_id is required", map[string]string{"primary_id": "required"})
		return
	}
	if len(secondaryIDs) == 0 || len(secondaryIDs) > maxMergeSecondaries {
		api.WriteError(w, r, http.StatusBadRequest, "secondary_ids must contain 1 to 20 ids", map[string]string{"secondary_ids": "invalid"})
		return
	}
	if slices.Contains(secondaryIDs, primaryID) {
		api.WriteError(w, r, http.StatusBadRequest, "primary_id cannot be included in secondary_ids", map[string]string{"secondary_ids": "invalid"})
		return
	}
	if len(input.Fields) > 0 {
		if status, msg, fields := a.validateBulkEditableFields(r, definition, input.Fields); status != 0 {
			api.WriteError(w, r, status, msg, fields)
			return
		}
	}
	r = a.withActor(r)
	schema, _ := a.Service.GetSchema(r.Context(), definition.ID)

	var finalPrimary collections.Record
	totalRepointed := 0
	err := a.Service.InTransaction(r.Context(), func(tx collections.Service) error {
		txAPI := a
		txAPI.Service = tx
		if subject, restricted := a.restriction(r, definition); restricted && !txAPI.owns(r.Context(), definition, subject, primaryID) {
			return collections.ErrRecordNotFound
		}
		primary, gErr := tx.GetRecord(r.Context(), definition.ID, primaryID)
		if gErr != nil {
			return gErr
		}
		if input.PrimaryVersion > 0 && primary.Version != input.PrimaryVersion {
			return collections.ErrVersionConflict
		}
		if definition.RequireVersion && input.PrimaryVersion < 1 {
			return collections.ErrVersionConflict
		}
		for _, secID := range secondaryIDs {
			if subject, restricted := a.restriction(r, definition); restricted && !txAPI.owns(r.Context(), definition, subject, secID) {
				return collections.ErrRecordNotFound
			}
			if pErr := txAPI.guardPeriod(r, definition, secID, nil); pErr != nil {
				return pErr
			}
			if _, gErr := tx.GetRecord(r.Context(), definition.ID, secID); gErr != nil {
				return gErr
			}
		}

		finalPrimary = primary
		if len(input.Fields) > 0 {
			normalized := toStorage(schema, input.Fields)
			merged := maps.Clone(primary.Data)
			if merged == nil {
				merged = make(map[string]any)
			}
			for k, v := range input.Fields {
				if v == nil {
					delete(merged, k)
				} else if nv, ok := normalized[k]; ok {
					merged[k] = nv
				} else {
					merged[k] = v
				}
			}
			if pErr := txAPI.guardPeriod(r, definition, primaryID, merged); pErr != nil {
				return pErr
			}
			if _, lErr := txAPI.checkLineWritePermissions(r, definition, primaryID, merged); lErr != nil {
				return lErr
			}
			if roErr := a.checkConditionalReadOnly(r, definition, primary.Data, merged); roErr != nil {
				return roErr
			}
			updated, uErr := tx.UpdateRecordVersion(r.Context(), definition.ID, primaryID, merged, primary.Version)
			if uErr != nil {
				return uErr
			}
			finalPrimary = updated
		} else if pErr := txAPI.guardPeriod(r, definition, primaryID, nil); pErr != nil {
			return pErr
		}

		for _, secID := range secondaryIDs {
			count, rErr := tx.RepointIncomingRelations(r.Context(), definition.ID, secID, primaryID)
			if rErr != nil {
				return rErr
			}
			totalRepointed += count
			if dErr := tx.DeleteRecord(r.Context(), definition.ID, secID); dErr != nil {
				return dErr
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errFieldWriteForbidden) {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return
		}
		writeServiceError(w, r, err, schema)
		return
	}

	if a.Audit != nil {
		afterJSON, _ := json.Marshal(map[string]any{
			"primary_id":      primaryID,
			"secondary_ids":   secondaryIDs,
			"repointed_count": totalRepointed,
			"actor":           collections.ActorFromContext(r.Context()),
			"at":              time.Now().UTC().Format(time.RFC3339Nano),
		})
		_ = a.Audit.RecordDetails(r.Context(), "content.merge", definition.ID+"/"+primaryID, nil, afterJSON)
	}

	api.WriteData(w, http.StatusOK, a.present(r, definition.ID, Flatten(finalPrimary)), map[string]any{
		"merged_ids":      secondaryIDs,
		"repointed_count": totalRepointed,
	})
}

func isBulkServerManagedField(d Definition, f Field) bool {
	if f.Sequence != nil || f.Computed != "" || f.Rollup != nil {
		return true
	}
	if d.States != nil && d.States.Field == f.ID {
		return true
	}
	if d.FXLock != nil && d.FXLock.BaseAmountField == f.ID {
		return true
	}
	for _, other := range d.Fields {
		if other.Kind == "lines" && isLineRollupTarget(other, f.ID) {
			return true
		}
	}
	return false
}

func (a AdminAPI) checkConditionalReadOnly(_ *http.Request, definition Definition, stored, next map[string]any) error {
	for _, f := range definition.Fields {
		if strings.TrimSpace(f.ReadOnlyWhen) == "" {
			continue
		}
		locked, err := collections.EvalCondition(f.ReadOnlyWhen, stored)
		if err != nil {
			return &hookError{status: http.StatusUnprocessableEntity, message: f.ID + " is read-only"}
		}
		if !locked {
			continue
		}
		if !sameConditionalValue(stored[f.ID], next[f.ID]) {
			return &hookError{status: http.StatusUnprocessableEntity, message: f.ID + " is read-only"}
		}
	}
	return nil
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
