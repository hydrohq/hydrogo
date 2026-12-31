package contenttypes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/audit"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/printdoc"
	"github.com/hydrohq/hydrogo/internal/realtime"
)

const maxBodyBytes = collections.MaxRecordBytes + 4096

// AdminAPI is the admin JSON API of the YAML content types, mounted under
// /api/v1/admin/content/{type} (see admin_http.go) and backed by
// collections.Service.
type AdminAPI struct {
	Service collections.Service
	Types   []Definition
	// TypesFunc optionally supplies the definitions dynamically.
	TypesFunc func() []Definition
	// TypesForContext optionally supplies tenant-scoped definitions per request.
	TypesForContext func(context.Context) []Definition
	// Actor names the user making a change (stored with revisions).
	Actor func(*http.Request) string
	// Locales are the site's content locales (see localization.go).
	Locales Locales
	// Can reports whether the request's user holds a named permission, used by
	// state transitions that need one. Nil denies every permissioned step.
	Can func(r *http.Request, permission string) bool
	// Authorize reports whether the request may read (write false) or change
	// (write true) content. Nil denies every request.
	Authorize func(r *http.Request, write bool) bool
	// Subject names the signed-in user as record owners are written (their
	// e-mail address); used by Definition.Access.
	Subject func(r *http.Request) string
	// Hook calls a configured hook service for Definition.Hooks; nil means
	// none is configured.
	Hook HookCaller
	// Audit optionally records detailed audit events for amend workflows.
	Audit audit.DetailRecorder
	// Activity supplies audit events for the record timeline; nil leaves it
	// revision-only.
	Activity ActivityReader
	// ActionRunner executes declarative actions; nil refuses every execution.
	ActionRunner ActionRunner
	// Idempotency stores action results for Idempotency-Key retries; nil
	// refuses a request that sends the header.
	Idempotency ActionIdempotency

	// hooksDone is set on the copy that runs a batch, whose hooks were
	// consulted before the transaction began.
	hooksDone bool
	// Presence tracks active editors in process memory.
	Presence *realtime.Presence
	// CalendarLocks serializes calendar writers; nil uses the shared process
	// registry.
	CalendarLocks *KeyedMutex
	// WriteIdempotency remembers recent calendar write results; nil uses the
	// shared process store.
	WriteIdempotency *IdempotencyStore
	// Print renders XSS-safe html/template print documents. When nil, a default
	// built-in engine is used lazily.
	Print *printdoc.Engine
	// PDFConverter optionally converts rendered print HTML via an external
	// sidecar. Nil (default) keeps PDF sidecar disabled.
	PDFConverter printdoc.PDFConverter
	// Attachments stores private record-scoped file metadata.
	Attachments AttachmentStore
	// AttachmentBlobs stores private attachment bytes (never exposed in media gallery).
	AttachmentBlobs AttachmentBlobStore
	// ImportStore tracks dry-run tokens and Idempotency-Key leases for imports.
	ImportStore *ImportIdempotencyStore
	// SavedViews stores per-user and shared saved list views.
	SavedViews *SavedViewStore
	// Notes stores internal comments, pinned notes, mentions, and follow-up tasks.
	Notes *NoteStore
	// NoteEvents optionally publishes content.note_added / content.note_assigned events.
	NoteEvents NoteEventEmitter
	// Communications lists/retries outbound notifications linked to a record.
	Communications CommunicationStore
	// Favorites stores per-user pinned sidebar records, saved views, and collections.
	Favorites *FavoriteStore
	// InboundComms ingests inbound customer messages correlated to records.
	InboundComms *InboundCommStore
}

func (a AdminAPI) types() []Definition {
	if a.TypesFunc != nil {
		return a.TypesFunc()
	}
	return a.Types
}

// withActor attaches the acting user to the request context for writes.
func (a AdminAPI) withActor(r *http.Request) *http.Request {
	if a.Actor == nil {
		return r
	}
	return r.WithContext(collections.WithActor(r.Context(), a.Actor(r)))
}

// save creates (empty id) or updates a record from a JSON payload. A drafts
// type's status is kept server-side: new records are drafts and updates keep
// the stored status, whatever the payload says.
func (a AdminAPI) save(r *http.Request, schema collections.Schema, id string, payload map[string]any) (map[string]any, error) {
	r = a.withActor(r)
	expectedVersion := 0
	if version, ok := payload["version"].(float64); ok {
		expectedVersion = int(version)
	}
	source, copyLines, err := linesCopyFrom(payload)
	if err != nil {
		return nil, err
	}
	if definition, ok := definitionByID(a.types(), schema.ID); ok {
		if err := a.scopePayload(r, definition, id, payload); err != nil {
			return nil, err
		}
		guardedVersion, guarded, preserve, err := a.checkWritePermissions(r, definition, id, payload)
		if err != nil {
			return nil, err
		}
		if guarded && id != "" {
			// Bind the write to the version the permission check read. A
			// concurrent update since then turns into a 409 instead of silently
			// replacing an authorized value with the old protected one.
			if expectedVersion > 0 && expectedVersion != guardedVersion {
				return nil, &saveError{err: collections.ErrVersionConflict, data: toStorage(schema, payload)}
			}
			expectedVersion = guardedVersion
			// A save replaces the record, so a protected field the caller did not
			// send keeps its stored value instead of being deleted.
			for fieldID, value := range preserve {
				if _, present := payload[fieldID]; !present {
					payload[fieldID] = value
				}
			}
		}
		hiddenVersion, err := a.keepHidden(r, definition, id, payload)
		if err != nil {
			return nil, err
		}
		if hiddenVersion > 0 {
			// The hidden-field read must be part of the same CAS, otherwise a
			// value read here could be written back over a newer record.
			if expectedVersion > 0 && expectedVersion != hiddenVersion {
				return nil, &saveError{err: collections.ErrVersionConflict, data: toStorage(schema, payload)}
			}
			expectedVersion = hiddenVersion
		}
		lineVersion, err := a.checkLineWritePermissions(r, definition, id, payload)
		if err != nil {
			return nil, &saveError{err: err, data: toStorage(schema, payload)}
		}
		if lineVersion > 0 {
			// The cell carry-over read the record; bind the write to that read
			// so a concurrent update turns into a 409 instead of letting the
			// carried hidden value overwrite a newer one.
			if expectedVersion > 0 && expectedVersion != lineVersion {
				return nil, &saveError{err: collections.ErrVersionConflict, data: toStorage(schema, payload)}
			}
			expectedVersion = lineVersion
		}
		if err := a.guardPeriod(r, definition, id, payload); err != nil {
			return nil, err
		}
		lockedPreserve, err := a.guardConditionalReadOnly(r, definition, id, payload)
		if err != nil {
			return nil, err
		}
		for fieldID, value := range lockedPreserve {
			if _, present := payload[fieldID]; !present {
				payload[fieldID] = value
			}
		}
		// A PUT/PATCH on an existing record may carry only the fields being
		// changed (the documented view-tab and API-client usage). Fill the
		// omitted plain fields from the stored record after the permission
		// carries above have bound their reads/versions, so a partial update
		// does not fail with "starts_at required" or wipe untouched columns.
		// Sending null or "" still clears a field explicitly.
		if id != "" && (r.Method == http.MethodPut || r.Method == http.MethodPatch) {
			existing, err := a.Service.GetRecord(r.Context(), schema.ID, id)
			if err != nil {
				return nil, err
			}
			if expectedVersion > 0 && expectedVersion != existing.Version {
				return nil, &saveError{err: collections.ErrVersionConflict, data: toStorage(schema, payload)}
			}
			filled := false
			for _, field := range definition.Fields {
				if _, present := payload[field.ID]; present {
					continue
				}
				// Hidden and protected fields keep their dedicated carry-over
				// path (keepHidden / checkWritePermissions / line cell carry-over),
				// which also binds the save to the version it read. Filling them
				// here would bypass that check or look like a forbidden write.
				if !a.fieldReadable(r, field) || !a.fieldWritable(r, field) {
					continue
				}
				if value, ok := existing.Data[field.ID]; ok {
					payload[field.ID] = value
					filled = true
				}
			}
			// Bind a true partial write to the version we just read so two
			// concurrent partial PUTs cannot silently overwrite each other's
			// fields with values read before the other save committed. Types
			// with require_version or a calendar guard keep demanding an
			// explicit version from the caller.
			if filled && expectedVersion == 0 && !definition.RequireVersion && schema.Calendar == nil {
				expectedVersion = existing.Version
			}
		}
		if !a.hooksDone {
			on := "create"
			if id != "" {
				on = "update"
			}
			if err := a.runHooks(r, definition, HookEvent{On: on, ID: id, Fields: toStorage(schema, payload)}); err != nil {
				return nil, err
			}
		}
	}
	var auditBefore map[string]any
	if a.Audit != nil && id != "" {
		if existing, getErr := a.Service.GetRecord(r.Context(), schema.ID, id); getErr == nil {
			auditBefore = existing.Data
		}
	}
	persist := func(service collections.Service) (collections.Record, error) {
		if copyLines {
			// The source read and the write share one transaction.
			if err := a.applyLinesCopyFrom(r, service, schema, source, payload); err != nil {
				return collections.Record{}, err
			}
		}
		data := toStorage(schema, payload)
		if err := a.keepStatusWith(service, r, schema.ID, id, data); err != nil {
			return collections.Record{}, &saveError{err: err, data: data}
		}
		if id == "" {
			return service.CreateRecord(r.Context(), schema.ID, data)
		}
		return service.UpdateRecordVersion(r.Context(), schema.ID, id, data, expectedVersion)
	}
	var record collections.Record
	if copyLines {
		err = a.Service.InTransaction(r.Context(), func(tx collections.Service) error {
			saved, err := persist(tx)
			record = saved
			return err
		})
	} else {
		record, err = persist(a.Service)
	}
	if err != nil {
		return nil, &saveError{err: err, data: toStorage(schema, payload)}
	}
	auditAction := "content.create"
	if id != "" {
		auditAction = "content.update"
	}
	// Revisioned types already expose creates and updates on the unified
	// timeline through their stored revisions; a second content.* audit entry
	// would show every save twice.
	if !schema.Revisions {
		a.recordContentAudit(r, auditAction, schema.ID, record.ID, auditBefore, record.Data)
	}
	return a.present(r, schema.ID, Flatten(record)), nil
}

// recordContentAudit writes a detailed audit event targeted at "type/id" so
// the record's unified activity timeline can show field changes even for types
// without revisions. Audit failures never fail the content write (the
// admin.request audit row still exists).
func (a AdminAPI) recordContentAudit(r *http.Request, action, typeID, id string, before, after map[string]any) {
	if a.Audit == nil || id == "" {
		return
	}
	var beforeJSON, afterJSON []byte
	if before != nil {
		beforeJSON, _ = json.Marshal(before)
	}
	if after != nil {
		afterJSON, _ = json.Marshal(after)
	}
	_ = a.Audit.RecordDetails(r.Context(), action, typeID+"/"+id, beforeJSON, afterJSON)
}

// saveError carries the submitted data so validation failures can name the
// offending fields.
type saveError struct {
	err  error
	data map[string]any
}

func (e *saveError) Error() string { return e.err.Error() }
func (e *saveError) Unwrap() error { return e.err }

// Flatten returns a record as one JSON object with its fields next to the
// id, version and timestamps.
func Flatten(record collections.Record) map[string]any {
	result := make(map[string]any, len(record.Data)+4)
	for key, value := range record.Data {
		result[key] = value
	}
	result["id"] = record.ID
	result["version"] = record.Version
	result["created_at"] = record.CreatedAt
	result["updated_at"] = record.UpdatedAt
	return result
}

// present rewrites stored RFC 3339 dates into the value format of the
// matching input (date or datetime-local) and adds the status of a drafts
// type, so a record reads back exactly as a client submits it.
func (a AdminAPI) present(r *http.Request, typeID string, record map[string]any) map[string]any {
	for _, definition := range a.types() {
		if definition.ID != typeID {
			continue
		}
		if definition.Drafts {
			record[StatusField] = recordStatus(record)
		}
		for _, field := range definition.Fields {
			if field.Kind == "lines" {
				presentLineCells(field, record)
				continue
			}
			text, ok := record[field.ID].(string)
			if !ok {
				continue
			}
			switch field.Kind {
			case "date":
				if parsed, err := time.Parse(time.RFC3339, text); err == nil {
					record[field.ID] = parsed.UTC().Format("2006-01-02")
				}
			case "datetime":
				record[field.ID] = presentDateTime(text)
			}
		}
		for _, field := range a.hiddenFields(r, definition) {
			delete(record, field.ID)
		}
		a.filterLineCells(r, definition, record)
	}
	return record
}

// presentLineCells rewrites stored date and datetime cells of a lines field the
// way a top-level field reads back, so a client round-trip keeps the value.
func presentLineCells(field Field, record map[string]any) {
	rows, ok := lineRows(record[field.ID])
	if !ok {
		return
	}
	for _, row := range rows {
		for _, cell := range field.Fields {
			text, ok := row[cell.ID].(string)
			if !ok {
				continue
			}
			switch cell.Kind {
			case "date":
				if parsed, err := time.Parse(time.RFC3339, text); err == nil {
					row[cell.ID] = parsed.UTC().Format("2006-01-02")
				}
			case "datetime":
				row[cell.ID] = presentDateTime(text)
			}
		}
	}
}

// presentDateTime renders a stored RFC 3339 instant the way a datetime-local
// input reads it: UTC, to the minute, or to the second when the value has
// seconds. Dropping them would silently change the value of an API client
// that reads a record and writes it back.
func presentDateTime(stored string) string {
	parsed, err := time.Parse(time.RFC3339, stored)
	if err != nil {
		return stored
	}
	parsed = parsed.UTC()
	if parsed.Second() != 0 || parsed.Nanosecond() != 0 {
		return parsed.Format("2006-01-02T15:04:05")
	}
	return parsed.Format("2006-01-02T15:04")
}

// storageDateLayouts are the spellings a client may submit for a date or datetime.
var storageDateLayouts = []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"}

// toStorage keeps only schema fields and converts date values
// ("2006-01-02" or "2006-01-02T15:04") to RFC 3339.
func toStorage(schema collections.Schema, payload map[string]any) map[string]any {
	data := make(map[string]any, len(schema.Fields))
	for _, field := range schema.Fields {
		value, ok := payload[field.ID]
		if !ok {
			continue
		}
		if text, isText := value.(string); isText && field.Kind == collections.DateTime && text != "" {
			for _, layout := range storageDateLayouts {
				if parsed, err := time.Parse(layout, text); err == nil {
					value = parsed.UTC().Format(time.RFC3339)
					break
				}
			}
		}
		if field.Kind == collections.Lines {
			value = storageLineCells(field, value)
		}
		data[field.ID] = value
	}
	return data
}

// storageLineCells converts the date and datetime cells of incoming rows to the
// stored RFC 3339 shape, like a top-level date field. Other values are left for
// the schema validation to check.
func storageLineCells(field collections.Field, value any) any {
	rows, ok := lineRows(value)
	if !ok {
		return value
	}
	for _, row := range rows {
		for _, cell := range field.Fields {
			text, isText := row[cell.ID].(string)
			if !isText || cell.Kind != collections.DateTime || text == "" {
				continue
			}
			for _, layout := range storageDateLayouts {
				if parsed, err := time.Parse(layout, text); err == nil {
					row[cell.ID] = parsed.UTC().Format(time.RFC3339)
					break
				}
			}
		}
	}
	return value
}

// writeServiceError maps collection errors onto API responses: 404 for
// unknown types, records, revisions and locales; 400 for bad queries and
// transitions; 409 for a stale version; 422 with per-field codes for
// validation and uniqueness failures.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, schema collections.Schema) {
	if api.WritePublicError(w, r, err) {
		return
	}
	status, message, fields := serviceFailure(err, schema)
	api.WriteError(w, r, status, message, fields)
}

// serviceFailure maps a service error to the HTTP status, message and field
// codes of its error response.
func serviceFailure(err error, schema collections.Schema) (int, string, map[string]string) {
	var data map[string]any
	var submitted *saveError
	if errors.As(err, &submitted) {
		data = submitted.data
	}
	var rejected *hookError
	if errors.As(err, &rejected) {
		return rejected.status, rejected.message, nil
	}
	switch {
	case errors.Is(err, collections.ErrCollectionNotFound), errors.Is(err, collections.ErrRecordNotFound),
		errors.Is(err, collections.ErrRevisionNotFound), errors.Is(err, collections.ErrNotLocalized),
		errors.Is(err, errNoRevisions), errors.Is(err, errLocale):
		return http.StatusNotFound, "not found", nil
	case errors.Is(err, errBatchForbidden), errors.Is(err, errCopyForbidden):
		return http.StatusForbidden, "forbidden", nil
	case errors.Is(err, errFieldWriteForbidden):
		var forbidden *fieldWriteForbiddenError
		if errors.As(err, &forbidden) && forbidden.fieldID != "" {
			return http.StatusForbidden, "forbidden", map[string]string{forbidden.fieldID: "forbidden"}
		}
		return http.StatusForbidden, "forbidden", nil
	case errors.Is(err, collections.ErrRuleViolated):
		_, text, _ := strings.Cut(err.Error(), ": ")
		return http.StatusUnprocessableEntity, text, map[string]string{"_rule": text}
	case errors.Is(err, collections.ErrTransitionForbidden):
		return http.StatusForbidden, "forbidden", nil
	case errors.Is(err, collections.ErrTransitionInputInvalid):
		_, text, _ := strings.Cut(err.Error(), ": ")
		return http.StatusUnprocessableEntity, "invalid transition input: " + text, map[string]string{"_inputs": text}
	case errors.Is(err, collections.ErrActionInputInvalid):
		_, text, _ := strings.Cut(err.Error(), ": ")
		return http.StatusUnprocessableEntity, "invalid action input: " + text, map[string]string{"_inputs": text}
	case errors.Is(err, collections.ErrActionForbidden):
		return http.StatusForbidden, "forbidden", nil
	case errors.Is(err, collections.ErrActionNotFound):
		return http.StatusNotFound, "not found", nil
	case errors.Is(err, ErrActionIdempotencyMismatch):
		return http.StatusConflict, "idempotency key was already used for another request", nil
	case errors.Is(err, ErrActionIdempotencyUnavailable):
		return http.StatusNotImplemented, "idempotency is not available", nil
	case errors.Is(err, errActionBody), errors.Is(err, errActionSelection):
		return http.StatusBadRequest, err.Error(), nil
	case errors.Is(err, collections.ErrTransitionNotAllowed):
		_, text, _ := strings.Cut(err.Error(), ": ")
		return http.StatusUnprocessableEntity, "transition not allowed: " + text, map[string]string{"_state": text}
	case errors.Is(err, collections.ErrNoStates), errors.Is(err, collections.ErrNoAmend):
		return http.StatusNotFound, "not found", nil
	case errors.Is(err, collections.ErrFXLocked):
		fields := map[string]string{}
		if schema.FXLock != nil {
			fields[schema.FXLock.CurrencyField] = "locked"
			fields[schema.FXLock.FXRateField] = "locked"
		}
		return http.StatusConflict, err.Error(), fields
	case errors.Is(err, collections.ErrAlreadyAmended):
		return http.StatusConflict, "record has already been amended", nil
	case errors.Is(err, collections.ErrAmendNotAllowed):
		_, text, _ := strings.Cut(err.Error(), ": ")
		return http.StatusUnprocessableEntity, text, map[string]string{"_amend": text}
	case errors.Is(err, errBatchOperation):
		return http.StatusBadRequest, "invalid operation", nil
	case errors.Is(err, collections.ErrInvalidQuery):
		return http.StatusBadRequest, "invalid list query", nil
	case errors.Is(err, collections.ErrInvalidLocale):
		return http.StatusBadRequest, "unsupported locale", nil
	case errors.Is(err, errTransition):
		return http.StatusBadRequest, "transition not allowed", nil
	case errors.Is(err, collections.ErrVersionConflict):
		return http.StatusConflict, "the record was changed by someone else", nil
	case errors.Is(err, collections.ErrCalendarConflict):
		var conflict *collections.CalendarConflictError
		fields := map[string]string{}
		if errors.As(err, &conflict) {
			fields["record_id"] = conflict.RecordID
			fields["starts_at"] = conflict.StartsAt
			fields["ends_at"] = conflict.EndsAt
			fields["resource"] = conflict.Resource
		}
		return http.StatusConflict, "the time slot overlaps another record", fields
	case errors.Is(err, collections.ErrCalendarVersionRequired):
		return http.StatusConflict, "a version is required to change a calendar record", map[string]string{"version": "required"}
	case errors.Is(err, collections.ErrCalendarWindow):
		var window *collections.CalendarWindowError
		fields := map[string]string{}
		if errors.As(err, &window) {
			fields[window.Field] = window.Message
		}
		return http.StatusBadRequest, "invalid calendar window", fields
	case errors.Is(err, collections.ErrRecordInUse):
		var inUse *collections.RecordInUseError
		fields := map[string]string{}
		if errors.As(err, &inUse) {
			fields["relation"] = inUse.FieldID
			fields["referencing_collection"] = inUse.ReferencingCollection
			fields["referencing_record_id"] = inUse.ReferencingRecordID
		}
		return http.StatusConflict, "other records still refer to this one; remove or change them first", fields
	case errors.Is(err, collections.ErrUniqueValue):
		fields := map[string]string{}
		for _, field := range schema.Fields {
			if _, present := data[field.ID]; field.Unique && present {
				fields[field.ID] = "taken"
			}
		}
		return http.StatusUnprocessableEntity, "validation failed", fields
	case errors.Is(err, collections.ErrInvalidRecord):
		fields := map[string]string{}
		if _, id, found := strings.Cut(err.Error(), ": "); found {
			code := "invalid"
			if value, present := data[id]; !present || value == nil || value == "" {
				code = "required"
			}
			fields[id] = code
		}
		return http.StatusUnprocessableEntity, "validation failed", fields
	default:
		return http.StatusInternalServerError, "request could not be completed", nil
	}
}
