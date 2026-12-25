package contenttypes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

var defaultConversionLocks = NewKeyedMutex()

type convertRequest struct {
	Version   int            `json:"version"`
	Overrides map[string]any `json:"overrides,omitempty"`
}

func decodeConvertRequest(r *http.Request) (convertRequest, error) {
	var input convertRequest
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return input, nil
	}
	limited := io.LimitReader(r.Body, api.DefaultMaxBodyBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return input, err
	}
	if int64(len(raw)) > api.DefaultMaxBodyBytes {
		return input, errors.New("request body too large")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return input, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&input); err != nil {
		return input, err
	}
	return input, nil
}

// convert runs a declarative document conversion atomically:
// POST /api/v1/admin/content/{type}/{id}/convert/{conversion}
func (a AdminAPI) convert(w http.ResponseWriter, r *http.Request) {
	sourceDef, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	convID := r.PathValue("conversion")
	conv, found := sourceDef.conversionByID(convID)
	if !found {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	targetDef, targetExists := definitionByID(a.types(), conv.Target)
	if !targetExists {
		api.WriteError(w, r, http.StatusNotFound, "target collection not found", nil)
		return
	}
	if !a.allowed(r, targetDef, true, true) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	if conv.SourceState != "" && !a.allowed(r, sourceDef, true, true) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	if conv.Permission != "" && (a.Can == nil || !a.Can(r, conv.Permission)) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	sourceID := r.PathValue("id")
	if subject, restricted := a.restriction(r, sourceDef); restricted && !a.owns(r.Context(), sourceDef, subject, sourceID) {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	if conv.SourceState != "" {
		if err := a.guardPeriod(r, sourceDef, sourceID, nil); err != nil {
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
	}

	input, err := decodeConvertRequest(r)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid request body", nil)
		return
	}
	r = a.withActor(r)
	can := func(permission string) bool { return a.Can != nil && a.Can(r, permission) }

	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(idemKey) > MaxIdempotencyKeyBytes {
		api.WriteError(w, r, http.StatusBadRequest, "invalid Idempotency-Key header", nil)
		return
	}
	tenantID := ""
	if scope, scErr := tenant.FromContext(r.Context()); scErr == nil {
		tenantID = scope.TenantID
	}
	idemStore := a.WriteIdempotency
	if idemStore == nil {
		idemStore = defaultIdempotency
	}
	idemScope := sourceDef.ID + "/" + sourceID + "/convert/" + conv.ID
	var idemFingerprint string
	if idemKey != "" {
		fpBytes, _ := json.Marshal(input)
		sum := sha256.Sum256(fpBytes)
		idemFingerprint = hex.EncodeToString(sum[:])
		if cached, status, fp, hit := idemStore.Get(tenantID, idemScope, idemKey); hit {
			if fp != idemFingerprint {
				api.WriteError(w, r, http.StatusConflict, "idempotency key was already used for another request", nil)
				return
			}
			api.WriteJSON(w, status, cached)
			return
		}
	}

	sourceTypeField := resolveBacklinkField(targetDef, conv.SourceTypeField, "source_type")
	sourceIDField := resolveBacklinkField(targetDef, conv.SourceIDField, "source_id")
	if conv.Single && sourceIDField == "" {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "single conversion requires target source_id field", nil)
		return
	}

	var unlock func()
	var sessionUnlock func()
	if conv.Single {
		lockKey := tenantID + ":convert:" + sourceDef.ID + ":" + sourceID + ":" + conv.ID
		unlock = defaultConversionLocks.Lock(lockKey)
		if sessionLocker, ok := a.Service.Repository.(collections.SessionAdvisoryLocker); ok {
			release, held, lockErr := sessionLocker.AdvisoryLockSession(r.Context(), lockKey)
			if lockErr != nil {
				unlock()
				writeServiceError(w, r, lockErr, collections.Schema{})
				return
			}
			if held {
				sessionUnlock = release
			}
		}
	}
	if unlock != nil {
		defer unlock()
	}
	if sessionUnlock != nil {
		defer sessionUnlock()
	}

	var created collections.Record
	var updatedSource collections.Record
	sourceChanged := false
	targetSchema, _ := a.Service.GetSchema(r.Context(), targetDef.ID)

	txErr := a.Service.InTransaction(r.Context(), func(tx collections.Service) error {
		if conv.Single && sessionUnlock == nil {
			lockKey := tenantID + ":convert:" + sourceDef.ID + ":" + sourceID + ":" + conv.ID
			if locker, ok := tx.Repository.(collections.AdvisoryLocker); ok {
				release, err := locker.AdvisoryLock(r.Context(), lockKey)
				if err != nil {
					return err
				}
				defer release()
			}
		}
		sourceRec, err := tx.GetRecord(r.Context(), sourceDef.ID, sourceID)
		if err != nil {
			return err
		}
		if input.Version > 0 && sourceRec.Version != input.Version {
			return collections.ErrVersionConflict
		}
		if len(conv.FromStates) > 0 {
			currState := ""
			if sourceDef.States != nil {
				currState, _ = sourceRec.Data[sourceDef.States.Field].(string)
				if currState == "" {
					currState = sourceDef.States.Initial
				}
			}
			if !slices.Contains(conv.FromStates, currState) {
				return collections.ErrConversionNotAllowed
			}
		}
		if strings.TrimSpace(conv.When) != "" {
			ok, err := collections.EvalCondition(conv.When, sourceRec.Data)
			if err != nil || !ok {
				return collections.ErrConversionNotAllowed
			}
		}
		if conv.Single {
			where := []collections.Condition{{Field: sourceIDField, Op: collections.Equals, Value: sourceRec.ID, Typed: sourceRec.ID}}
			if sourceTypeField != "" {
				where = append(where, collections.Condition{Field: sourceTypeField, Op: collections.Equals, Value: sourceDef.ID, Typed: sourceDef.ID})
			}
			existing, err := tx.Repository.QueryRecords(r.Context(), targetDef.ID, collections.Query{Where: where, Limit: 1})
			if err != nil {
				return err
			}
			if len(existing) > 0 {
				return &collections.AlreadyConvertedError{TargetCollection: targetDef.ID, TargetID: existing[0].ID}
			}
		}

		targetData := a.buildConversionPayload(r, sourceDef, targetDef, conv, sourceRec.Data, input.Overrides, sourceTypeField, sourceRec.ID, sourceIDField)
		var extraUnique []string
		if conv.Single && sourceIDField != "" {
			extraUnique = append(extraUnique, sourceIDField)
		}
		created, err = tx.CreateRecordWithUnique(r.Context(), targetDef.ID, targetData, conv.TargetState, extraUnique)
		if err != nil {
			if errors.Is(err, collections.ErrUniqueValue) && conv.Single && sourceIDField != "" {
				if dup, qErr := tx.Repository.QueryRecords(r.Context(), targetDef.ID, collections.Query{
					Where: []collections.Condition{{Field: sourceIDField, Op: collections.Equals, Value: sourceRec.ID, Typed: sourceRec.ID}},
					Limit: 1,
				}); qErr == nil && len(dup) > 0 {
					return &collections.AlreadyConvertedError{TargetCollection: targetDef.ID, TargetID: dup[0].ID}
				}
				return collections.ErrAlreadyConverted
			}
			return err
		}
		if conv.SourceState != "" {
			if sourceDef.States != nil {
				currState, _ := sourceRec.Data[sourceDef.States.Field].(string)
				if currState == "" {
					currState = sourceDef.States.Initial
				}
				if currState != conv.SourceState {
					updatedSource, err = tx.ForceTransitionInTx(r.Context(), sourceDef.ID, sourceRec, conv.SourceState, can)
					if err != nil {
						return err
					}
					sourceChanged = true
				}
			}
		}
		return nil
	})
	if txErr != nil {
		if errors.Is(txErr, collections.ErrAlreadyConverted) {
			var already *collections.AlreadyConvertedError
			details := map[string]string{}
			if errors.As(txErr, &already) && already.TargetID != "" {
				details["target_id"] = already.TargetID
				details["target_type"] = already.TargetCollection
			}
			api.WriteError(w, r, http.StatusConflict, "record has already been converted", details)
			return
		}
		if errors.Is(txErr, collections.ErrConversionNotAllowed) {
			api.WriteError(w, r, http.StatusConflict, "conversion is not allowed in the current state", nil)
			return
		}
		writeServiceError(w, r, txErr, targetSchema)
		return
	}

	if a.Service.Hooks != nil {
		if a.Service.Hooks.AfterCreate != nil {
			a.Service.Hooks.AfterCreate(r.Context(), created)
		}
		if sourceChanged && a.Service.Hooks.AfterUpdate != nil {
			a.Service.Hooks.AfterUpdate(r.Context(), updatedSource)
		}
	}

	if a.Audit != nil {
		beforeJSON, _ := json.Marshal(map[string]any{
			"source_type":   sourceDef.ID,
			"source_id":     sourceID,
			"conversion_id": conv.ID,
		})
		afterJSON, _ := json.Marshal(map[string]any{
			"target_type":  targetDef.ID,
			"target_id":    created.ID,
			"actor":        collections.ActorFromContext(r.Context()),
			"converted_at": time.Now().UTC().Format(time.RFC3339Nano),
		})
		if err := a.Audit.RecordDetails(r.Context(), "content.convert", sourceDef.ID+"/"+sourceID, beforeJSON, afterJSON); err != nil {
			api.WriteError(w, r, http.StatusInternalServerError, "audit log failed", nil)
			return
		}
	}

	meta := map[string]any{
		"conversion":  conv.ID,
		"source_type": sourceDef.ID,
		"source_id":   sourceID,
		"target_type": targetDef.ID,
	}
	if sourceChanged {
		meta["source"] = a.present(r, sourceDef.ID, Flatten(updatedSource))
	}
	resp := map[string]any{
		"data": a.present(r, targetDef.ID, Flatten(created)),
		"meta": meta,
	}
	if idemKey != "" {
		idemStore.Put(tenantID, idemScope, idemKey, idemFingerprint, resp, http.StatusCreated)
	}
	api.WriteJSON(w, http.StatusCreated, resp)
}

func (a AdminAPI) buildConversionPayload(
	r *http.Request,
	sourceDef, targetDef Definition,
	conv Conversion,
	sourceData, overrides map[string]any,
	sourceTypeField, sourceID, sourceIDField string,
) map[string]any {
	targetData := make(map[string]any)
	sourceFields := make(map[string]Field, len(sourceDef.Fields))
	for _, f := range sourceDef.Fields {
		sourceFields[f.ID] = f
	}
	targetFields := make(map[string]Field, len(targetDef.Fields))
	for _, f := range targetDef.Fields {
		targetFields[f.ID] = f
	}

	// 1. Defaults first
	for k, v := range conv.Defaults {
		tf, ok := targetFields[k]
		if !ok || isServerManagedField(targetDef, tf) || !a.fieldWritable(r, tf) {
			continue
		}
		targetData[k] = v
	}

	// 2. Field mapping (explicit or auto-matching scalar/relation fields)
	if len(conv.Fields) > 0 {
		for targetID, sourceID := range conv.Fields {
			sf, okS := sourceFields[sourceID]
			tf, okT := targetFields[targetID]
			if !okS || !okT || isServerManagedField(targetDef, tf) {
				continue
			}
			if !a.fieldReadable(r, sf) || !a.fieldWritable(r, tf) {
				continue
			}
			if val, exists := sourceData[sourceID]; exists && val != nil {
				targetData[targetID] = cloneJSONValue(val)
			}
		}
	} else {
		for _, tf := range targetDef.Fields {
			if tf.Kind == "lines" || isServerManagedField(targetDef, tf) {
				continue
			}
			if tf.ID == sourceTypeField || tf.ID == sourceIDField {
				continue
			}
			sf, ok := sourceFields[tf.ID]
			if !ok || sf.Kind != tf.Kind || sf.Many != tf.Many {
				continue
			}
			if !a.fieldReadable(r, sf) || !a.fieldWritable(r, tf) {
				continue
			}
			if val, exists := sourceData[sf.ID]; exists && val != nil {
				targetData[tf.ID] = cloneJSONValue(val)
			}
		}
	}

	// 3. Copy line items preserving exact decimals and enforcing cell permissions
	if conv.shouldCopyLines() {
		if len(conv.Lines) > 0 {
			for _, lm := range conv.Lines {
				sf, okS := sourceFields[lm.Source]
				tf, okT := targetFields[lm.Target]
				if !okS || !okT {
					continue
				}
				if copied := a.copyLinesMapped(r, sf, tf, lm.Cells, sourceData[sf.ID]); copied != nil {
					targetData[tf.ID] = copied
				}
			}
		} else {
			for _, sf := range lineFields(sourceDef) {
				tf, ok := lineFieldByID(targetDef, sf.ID)
				if !ok {
					continue
				}
				if copied := a.copyLinesMapped(r, sf, tf, nil, sourceData[sf.ID]); copied != nil {
					targetData[tf.ID] = copied
				}
			}
		}
	}

	// 4. Caller overrides (cannot touch server-managed or backlink fields)
	for k, v := range overrides {
		if k == sourceTypeField || k == sourceIDField {
			continue
		}
		tf, ok := targetFields[k]
		if !ok || isServerManagedField(targetDef, tf) || !a.fieldWritable(r, tf) {
			continue
		}
		targetData[k] = v
	}

	// 5. Server-owned backlinks
	if sourceTypeField != "" {
		targetData[sourceTypeField] = sourceDef.ID
	}
	if sourceIDField != "" {
		targetData[sourceIDField] = sourceID
	}
	return targetData
}

func (a AdminAPI) copyLinesMapped(r *http.Request, sourceField, targetField Field, cellMap map[string]string, raw any) []any {
	rows, ok := lineRows(raw)
	if !ok {
		return nil
	}
	copied := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		cells := make(map[string]any)
		if len(cellMap) > 0 {
			for targetCellID, sourceCellID := range cellMap {
				if sc, known := lineCellByID(sourceField, sourceCellID); known && !a.fieldReadable(r, sc) {
					continue
				}
				if tc, known := lineCellByID(targetField, targetCellID); known && !a.fieldWritable(r, tc) {
					continue
				}
				if val, exists := row[sourceCellID]; exists && val != nil {
					cells[targetCellID] = cloneJSONValue(val)
				}
			}
		} else {
			for key, value := range row {
				if sc, known := lineCellByID(sourceField, key); known && !a.fieldReadable(r, sc) {
					continue
				}
				tc, known := lineCellByID(targetField, key)
				if !known || !a.fieldWritable(r, tc) {
					continue
				}
				if value != nil {
					cells[key] = cloneJSONValue(value)
				}
			}
		}
		copied = append(copied, cells)
	}
	return rowsValue(copied)
}

func cloneJSONValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return maps.Clone(typed)
	case []any:
		return slices.Clone(typed)
	default:
		return v
	}
}
