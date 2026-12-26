package contenttypes

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

// AdminAPIPath is where the content-type admin API is mounted; a type's
// own path is AdminAPIPath + "/" + id.
const AdminAPIPath = "/api/v1/admin/content"

// Routes lists the admin content API. Every route is protected; reads need
// Authorize(r, false) and mutations Authorize(r, true).
//
//	POST   /api/v1/admin/content-bulk-actions/{type}/{action} {ids, inputs, version|versions} bulk action
//	GET    /api/v1/admin/content/{type}?limit&offset&sort&search&filter[f]=&status=&locale=&expand=
//	GET    /api/v1/admin/content/{type}/calendar?from=&to=[&resource=][&limit=][&offset=]
//	POST   /api/v1/admin/content/{type}                     -> 201 record
//	GET    /api/v1/admin/content/{type}/{id}?locale=
//	PUT    /api/v1/admin/content/{type}/{id}   {version, fields...}
//	DELETE /api/v1/admin/content/{type}/{id}                -> 204
//	POST   .../{id}/workflow                   {target, version}
//	POST   .../{id}/state                      {to, version, inputs} (types with states)
//	POST   .../{id}/actions/{action}           {inputs, version} declarative action
//	GET    .../{id}/revisions?limit=
//	GET    .../{id}/revisions/{version}
//	POST   .../{id}/revisions/{version}/restore {version}
//	GET    .../{id}/locales
//	GET    .../{id}/locale/{locale}
//	PUT    .../{id}/locale/{locale}            {fields, version}
//	POST   .../{id}/locale/{locale}/copy       {from, version}
//	POST   .../{id}/presence                   heartbeat
//	GET    .../{id}/presence                   active editors
//	DELETE .../{id}/presence                   leave
//	GET    .../aggregate?group_by=&metrics=    counts and exact aggregates, per group
//	GET    .../views/counts                    badge counts of the saved tabs and Kanban columns
//	GET    .../_aggregate?group_by=&sum=       counts and exact sums, per group
//	GET    .../_export                         CSV of the matching records
//	GET    .../_template                       CSV/XLSX import template (empty or with examples)
//	POST   .../_import[?dry_run=1]             CSV/XLSX body, one atomic transaction
//	POST   .../_import/commit                  idempotent commit for a dry_run_token
//	POST   /api/v1/admin/content/_batch        {operations:[{op,type,id,version,fields}]} atomic
func (a AdminAPI) forRequest(r *http.Request) AdminAPI {
	if a.TypesForContext != nil && r != nil {
		cp := a
		cp.Types = a.TypesForContext(r.Context())
		cp.TypesFunc = nil
		cp.TypesForContext = nil
		return cp
	}
	return a
}

func (a AdminAPI) Routes() []router.Route {
	if a.ImportStore == nil {
		a.ImportStore = NewImportStore()
	}
	base := AdminAPIPath + "/{type}"
	record := base + "/{id}"
	handlers := []struct {
		pattern string
		handler func(AdminAPI, http.ResponseWriter, *http.Request)
	}{
		{"GET " + base, AdminAPI.list},
		{"GET " + base + ViewCountsPath, AdminAPI.viewCounts},
		{"GET " + base + "/saved-views", AdminAPI.listSavedViews},
		{"POST " + base + "/saved-views", AdminAPI.createSavedView},
		{"PATCH " + base + "/saved-views/{view_id}", AdminAPI.updateSavedView},
		{"DELETE " + base + "/saved-views/{view_id}", AdminAPI.deleteSavedView},
		{"GET " + base + "/calendar", AdminAPI.calendar},
		{"GET " + base + AdminAggregatePath, AdminAPI.aggregate},
		{"GET " + base + AggregatePath, AdminAPI.aggregate},
		{"GET " + base + "/_export", AdminAPI.export},
		{"GET " + base + "/_template", AdminAPI.importTemplate},
		{"POST " + base + "/_import", AdminAPI.importCSV},
		{"POST " + base + "/_import/commit", AdminAPI.commitImport},
		{"POST " + base, AdminAPI.create},
		{"POST " + BulkActionPath + "/{type}/{action}", AdminAPI.actions},
		{"GET " + record, AdminAPI.get},
		{"PUT " + record, AdminAPI.update},
		{"DELETE " + record, AdminAPI.delete},
		{"POST " + record + "/workflow", AdminAPI.workflow},
		{"POST " + record + "/state", AdminAPI.state},
		{"POST " + record + "/amend", AdminAPI.amend},
		{"POST " + record + "/convert/{conversion}", AdminAPI.convert},
		{"GET " + record + "/related", AdminAPI.related},
		{"GET " + record + "/related/{list}", AdminAPI.relatedRecords},
		{"GET " + record + "/activity", AdminAPI.activity},
		{"POST " + record + "/actions/{action}", AdminAPI.action},
		{"GET " + record + "/revisions", AdminAPI.revisions},
		{"GET " + record + "/revisions/{version}", AdminAPI.revision},
		{"POST " + record + "/revisions/{version}/restore", AdminAPI.restore},
		{"GET " + record + "/locales", AdminAPI.locales},
		{"GET " + record + "/locale/{locale}", AdminAPI.locale},
		{"POST " + record + "/locale/{locale}/copy", AdminAPI.copyLocale},
		{"PUT " + record + "/locale/{locale}", AdminAPI.saveLocale},
		{"GET " + record + "/print", AdminAPI.printRecord},
		{"GET " + record + "/print/{template}", AdminAPI.printRecord},
		{"GET " + record + "/attachments", AdminAPI.ListAttachments},
		{"POST " + record + "/attachments", AdminAPI.UploadAttachment},
		{"GET " + record + "/attachments/{att_id}", AdminAPI.DownloadAttachment},
		{"DELETE " + record + "/attachments/{att_id}", AdminAPI.DeleteAttachment},
	}
	routes := make([]router.Route, 0, len(handlers)+5)
	routes = append(routes, router.Route{Pattern: "POST " + BatchPath, Access: router.Protected, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.forRequest(r).batch(w, r)
	})})
	routes = append(routes, router.Route{Pattern: "GET /api/v1/admin/print/templates", Access: router.Protected, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.forRequest(r).printTemplates(w, r)
	})})
	for _, entry := range handlers {
		fn := entry.handler
		routes = append(routes, router.Route{Pattern: entry.pattern, Access: router.Protected, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fn(a.forRequest(r), w, r)
		})})
	}
	routes = append(routes, a.noteRoutes(record)...)
	routes = append(routes, a.bulkMergeRoutes(base)...)
	routes = append(routes, a.commRoutes(record)...)
	routes = append(routes, a.patchRoutes(record)...)
	routes = append(routes, a.trashRoutes(base)...)
	routes = append(routes, a.favoriteRoutes()...)
	routes = append(routes, a.inboundCommRoutes()...)
	if a.Presence != nil {
		routes = append(routes,
			router.Route{Pattern: "POST " + record + "/presence", Access: router.Protected, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.forRequest(r).presenceHeartbeat(w, r)
			})},
			router.Route{Pattern: "GET " + record + "/presence", Access: router.Protected, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.forRequest(r).presenceList(w, r)
			})},
			router.Route{Pattern: "POST " + record + "/presence/leave", Access: router.Protected, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.forRequest(r).presenceLeave(w, r)
			})},
		)
	}
	return routes
}

// resolve authorizes the request and looks up the type in the path. It
// answers 403 or 404 itself and reports false.
func (a AdminAPI) resolve(w http.ResponseWriter, r *http.Request, write bool) (Definition, adminstudio.Collection, bool) {
	definition, ok := definitionByID(a.types(), r.PathValue("type"))
	if !a.allowed(r, definition, ok, write) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return Definition{}, adminstudio.Collection{}, false
	}
	if !ok {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return Definition{}, adminstudio.Collection{}, false
	}
	if id := r.PathValue("id"); id != "" {
		if write {
			// Every change to a stored record (edit, delete, state step,
			// publish, restore, translation) stops at a closed period.
			if err := a.guardPeriod(r, definition, id, nil); err != nil {
				writeServiceError(w, r, err, collections.Schema{})
				return Definition{}, adminstudio.Collection{}, false
			}
		}
		if subject, restricted := a.restriction(r, definition); restricted && !a.owns(r.Context(), definition, subject, id) {
			api.WriteError(w, r, http.StatusNotFound, "not found", nil)
			return Definition{}, adminstudio.Collection{}, false
		}
	}
	return definition, AdminCollections([]Definition{definition}, a.Locales.Enabled())[0], true
}

// allowed decides access to one type. A type with its own permissions
// (Definition.Permissions) is governed by those alone; any other type, and an
// unknown one, by the generic content permissions behind Authorize.
func (a AdminAPI) allowed(r *http.Request, definition Definition, known, write bool) bool {
	if known {
		if permission := definition.Permissions.For(write); permission != "" {
			return a.Can != nil && a.Can(r, permission)
		}
	}
	return a.Authorize != nil && a.Authorize(r, write)
}

// listLocale resolves ?locale= for lists and reads: empty means the default
// locale; anything else must be configured. The second result says whether
// translations apply to this type in that locale.
func (a AdminAPI) listLocale(values url.Values, definition Definition) (string, bool, bool) {
	locale := values.Get("locale")
	if locale == "" {
		locale = a.Locales.Default
	}
	if locale != a.Locales.Default && !a.Locales.Has(locale) {
		return "", false, false
	}
	return locale, a.translatable(definition.ID, locale), true
}

// expansion loads related records for ?expand=.
func (a AdminAPI) expansion(r *http.Request) expansion {
	return expansion{
		visible: a.visibleTo(r),
		service: a.Service,
		target:  func(id string) (Definition, bool) { return definitionByID(a.types(), id) },
		present: func(definition Definition, record collections.Record) map[string]any {
			return a.present(r, definition.ID, Flatten(record))
		},
	}
}

func (a AdminAPI) list(w http.ResponseWriter, r *http.Request) {
	definition, collection, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	values := r.URL.Query()
	query, err := parsePublicQuery(values, definition)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	expand, err := a.expansion(r).parse(values, definition)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	// Records written before drafts were enabled have no status and count as
	// drafts when read, but cannot be matched by an equality filter. On types
	// without drafts, "status" may be a user field; parsePublicQuery has
	// already handled it as a field filter when it is filterable.
	if err := applyStatusFilter(&query, definition, values); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	locale, translate, ok := a.listLocale(values, definition)
	if !ok {
		api.WriteError(w, r, http.StatusBadRequest, "unsupported locale", nil)
		return
	}
	if err := a.checkFilters(r, definition, query); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	if subject, restricted := a.restriction(r, definition); restricted {
		if subject == "" {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return
		}
		query.Where = append(query.Where, collections.Condition{Field: definition.Access.Owner, Op: collections.Equals, Value: subject})
	}
	records, hasMore, err := a.page(r, definition.ID, query)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	var translations map[string]map[string]any
	if translate && len(records) > 0 {
		ids := make([]string, 0, len(records))
		for _, record := range records {
			ids = append(ids, record.ID)
		}
		if translations, err = a.ListLocalized(r, collection, ids, locale); err != nil {
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
	}
	expanded, err := a.expansion(r).load(r.Context(), expand, records)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	items := make([]map[string]any, 0, len(records))
	for _, record := range records {
		item := a.present(r, definition.ID, Flatten(record))
		if translation, ok := translations[record.ID]; ok {
			item = withFallback(item, translation)
		}
		if related, ok := expanded[record.ID]; ok {
			item["expanded"] = related
		}
		items = append(items, item)
	}
	meta := api.PaginationMeta{Limit: query.Limit, Offset: query.Offset, HasMore: hasMore}
	if hasMore && len(records) > 0 {
		meta.NextCursor = collections.NextCursor(query, records[len(records)-1])
	}
	api.WriteList(w, items, meta)
}

// page fetches one record past the page to learn whether more follow. At
// the query limit's maximum the extra record cannot be requested, so a full
// page reports more (the following page may then be empty).
func (a AdminAPI) page(r *http.Request, typeID string, query collections.Query) ([]collections.Record, bool, error) {
	limit := query.Limit
	if limit < 100 {
		query.Limit = limit + 1
	}
	records, err := a.Service.QueryRecords(r.Context(), typeID, query)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(records) > limit
	if hasMore {
		records = records[:limit]
	}
	if limit >= 100 && len(records) == limit {
		// No room to fetch one more: a full page may be followed by another,
		// so offer the cursor (the next page can come back empty).
		hasMore = true
	}
	return records, hasMore, nil
}

func (a AdminAPI) get(w http.ResponseWriter, r *http.Request) {
	definition, collection, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	locale, translate, ok := a.listLocale(r.URL.Query(), definition)
	if !ok {
		api.WriteError(w, r, http.StatusBadRequest, "unsupported locale", nil)
		return
	}
	id := r.PathValue("id")
	expand, err := a.expansion(r).parse(r.URL.Query(), definition)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	record, err := a.Service.GetRecord(r.Context(), definition.ID, id)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	item := a.present(r, definition.ID, Flatten(record))
	expanded, err := a.expansion(r).load(r.Context(), expand, []collections.Record{record})
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	if related, ok := expanded[record.ID]; ok {
		item["expanded"] = related
	}
	if translate {
		translations, err := a.ListLocalized(r, collection, []string{id}, locale)
		if err != nil {
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
		if translation, ok := translations[id]; ok {
			item = withFallback(item, translation)
		}
	}
	api.WriteData(w, http.StatusOK, item, nil)
}

func (a AdminAPI) create(w http.ResponseWriter, r *http.Request) {
	a.write(w, r, "", http.StatusCreated)
}

func (a AdminAPI) update(w http.ResponseWriter, r *http.Request) {
	a.write(w, r, r.PathValue("id"), http.StatusOK)
}

func (a AdminAPI) write(w http.ResponseWriter, r *http.Request, id string, status int) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var payload map[string]any
	if !api.DecodeJSON(w, r, &payload, maxBodyBytes) {
		return
	}
	if payload == nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid JSON body", nil)
		return
	}
	schema, err := a.Service.GetSchema(r.Context(), definition.ID)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	key, err := idempotencyKey(r, payload)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid idempotency key", nil)
		return
	}
	if key == "" && definition.calendarView() != nil {
		// A reservation write must carry a key: a retried create would otherwise
		// collide with its own first attempt (409) instead of replaying it.
		api.WriteErrorCode(w, r, http.StatusBadRequest, "idempotency_key_required", "a calendar write requires an Idempotency-Key header or a payload idempotency_key", nil)
		return
	}
	if key == "" {
		record, err := a.writeRecord(r, definition, schema, id, payload)
		if err != nil {
			a.writeRecordError(w, r, err, schema)
			return
		}
		api.WriteData(w, status, record, nil)
		return
	}
	// One request at a time per key, so two deliveries of the same key cannot
	// both find the store empty and write twice.
	tenantID := requestTenant(r)
	unlock := a.locks().Lock("idempotency:" + tenantID + ":" + definition.ID + ":" + key)
	defer unlock()
	fingerprint := idempotencyFingerprint(id, payload)
	if record, storedStatus, storedFingerprint, ok := a.idempotency().Get(tenantID, definition.ID, key); ok {
		if storedFingerprint != fingerprint {
			// The same key with a different operation, record or payload is a
			// client mistake, not a replay: answering the first result would
			// hide that the second write never happened.
			api.WriteErrorCode(w, r, http.StatusConflict, "idempotency_conflict", "this Idempotency-Key was used for a different request", nil)
			return
		}
		// The stored record is presented again for this request, so a replay
		// gets exactly the response shape (and field hiding) of a fresh read.
		api.WriteData(w, storedStatus, a.present(r, definition.ID, record), nil)
		return
	}
	record, err := a.writeRecord(r, definition, schema, id, payload)
	if err != nil {
		// Failures are not remembered: a retried key may succeed once the
		// conflict or validation error is fixed.
		a.writeRecordError(w, r, err, schema)
		return
	}
	a.idempotency().Put(tenantID, definition.ID, key, fingerprint, record, status)
	api.WriteData(w, status, record, nil)
}

// writeRecord saves a create or update. The calendar slot guard lives in the
// collections save path, so this route and every other writer share it.
func (a AdminAPI) writeRecord(r *http.Request, definition Definition, schema collections.Schema, id string, payload map[string]any) (map[string]any, error) {
	return a.save(r, schema, id, payload)
}

// writeRecordError answers a failed create or update, naming calendar
// conflicts before falling back to the generic service error mapping.
func (a AdminAPI) writeRecordError(w http.ResponseWriter, r *http.Request, err error, schema collections.Schema) {
	if calendarWriteError(w, r, err) {
		return
	}
	writeServiceError(w, r, err, schema)
}

func (a AdminAPI) delete(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	r = a.withActor(r)
	if !a.hookGuard(w, r, definition, HookEvent{On: "delete", ID: r.PathValue("id"), Fields: a.storedFields(r, definition, r.PathValue("id"))}) {
		return
	}
	id := r.PathValue("id")
	var auditBefore map[string]any
	if a.Audit != nil {
		if existing, getErr := a.Service.GetRecord(r.Context(), definition.ID, id); getErr == nil {
			auditBefore = existing.Data
		}
	}
	if err := a.Service.DeleteRecord(r.Context(), definition.ID, id); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	if !definition.Revisions {
		a.recordContentAudit(r, "content.delete", definition.ID, id, auditBefore, nil)
	}
	w.WriteHeader(http.StatusNoContent)
}

// current answers the record after a change so clients learn the new version.
func (a AdminAPI) current(w http.ResponseWriter, r *http.Request, typeID, id string) {
	record, err := a.Service.GetRecord(r.Context(), typeID, id)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	api.WriteData(w, http.StatusOK, a.present(r, typeID, Flatten(record)), nil)
}

func (a AdminAPI) workflow(w http.ResponseWriter, r *http.Request) {
	definition, collection, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Target  string `json:"target"`
		Version int64  `json:"version"`
	}
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	id := r.PathValue("id")
	if err := a.Transition(r, collection, map[string]any{"id": id}, adminstudio.PublicationState(input.Target), input.Version); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	a.current(w, r, definition.ID, id)
}

func (a AdminAPI) revisions(w http.ResponseWriter, r *http.Request) {
	definition, collection, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > collections.MaxRevisionsPerRecord {
			api.WriteError(w, r, http.StatusBadRequest, "invalid list query", nil)
			return
		}
		limit = value
	}
	id := r.PathValue("id")
	if _, err := a.Service.GetRecord(r.Context(), definition.ID, id); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	summaries, err := a.ListRevisions(r, collection, id, limit)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	api.WriteList(w, summaries, api.PaginationMeta{Limit: limit, HasMore: false})
}

func revisionVersion(w http.ResponseWriter, r *http.Request) (int64, bool) {
	version, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil || version < 1 {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return 0, false
	}
	return version, true
}

func (a AdminAPI) revision(w http.ResponseWriter, r *http.Request) {
	_, collection, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	version, ok := revisionVersion(w, r)
	if !ok {
		return
	}
	snapshot, err := a.GetRevision(r, collection, r.PathValue("id"), version)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	api.WriteData(w, http.StatusOK, snapshot, nil)
}

func (a AdminAPI) restore(w http.ResponseWriter, r *http.Request) {
	definition, collection, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	version, ok := revisionVersion(w, r)
	if !ok {
		return
	}
	var input struct {
		Version int64 `json:"version"`
	}
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	id := r.PathValue("id")
	if err := a.RestoreRevision(r, collection, id, version, input.Version); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	a.current(w, r, definition.ID, id)
}

func (a AdminAPI) locales(w http.ResponseWriter, r *http.Request) {
	_, collection, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	options, err := a.LocaleOptions(r, collection)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	api.WriteData(w, http.StatusOK, options, nil)
}

// localized is the body of a locale read: the localized fields in that
// locale and the version to send back when saving them.
type localized struct {
	Fields  map[string]any `json:"fields"`
	Version int64          `json:"version"`
}

func (a AdminAPI) writeLocalized(w http.ResponseWriter, r *http.Request, collection adminstudio.Collection, id, locale string) {
	fields, version, err := a.GetLocalized(r, collection, id, locale)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	api.WriteData(w, http.StatusOK, localized{Fields: fields, Version: version}, nil)
}

func (a AdminAPI) locale(w http.ResponseWriter, r *http.Request) {
	_, collection, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	a.writeLocalized(w, r, collection, r.PathValue("id"), r.PathValue("locale"))
}

func (a AdminAPI) saveLocale(w http.ResponseWriter, r *http.Request) {
	_, collection, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input localized
	if !api.DecodeJSON(w, r, &input, maxBodyBytes) {
		return
	}
	if input.Fields == nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid JSON body", nil)
		return
	}
	id, locale := r.PathValue("id"), r.PathValue("locale")
	if err := a.SaveLocalized(r, collection, id, locale, input.Fields, input.Version); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	a.writeLocalized(w, r, collection, id, locale)
}

func (a AdminAPI) copyLocale(w http.ResponseWriter, r *http.Request) {
	_, collection, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input struct {
		From    string `json:"from"`
		Version int64  `json:"version"`
	}
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	id, locale := r.PathValue("id"), r.PathValue("locale")
	if err := a.CopyLocale(r, collection, id, input.From, locale, input.Version); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	a.writeLocalized(w, r, collection, id, locale)
}

func (a AdminAPI) presenceHeartbeat(w http.ResponseWriter, r *http.Request) {
	if a.Presence == nil {
		api.WriteError(w, r, http.StatusNotFound, "presence disabled", nil)
		return
	}
	_, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	id := r.PathValue("id")
	if len(id) > 128 || strings.ContainsAny(id, "\x00\r\n") {
		api.WriteError(w, r, http.StatusBadRequest, "invalid resource", nil)
		return
	}
	tenantID := "default"
	if scope, err := tenant.FromContext(r.Context()); err == nil && scope.TenantID != "" {
		tenantID = scope.TenantID
	}
	name := strings.TrimSpace(strings.SplitN(user.Email, "@", 2)[0])
	if name == "" {
		name = "Editor"
	}
	resource := "content:" + r.PathValue("type") + ":" + id
	if err := a.Presence.Heartbeat(realtime.PresenceSession{TenantID: tenantID, Resource: resource, UserID: user.ID, Email: user.Email, Name: name}); err != nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "presence is unavailable", nil)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	api.WriteData(w, http.StatusOK, a.Presence.Active(tenantID, resource, user.ID), nil)
}

func (a AdminAPI) presenceList(w http.ResponseWriter, r *http.Request) {
	if a.Presence == nil {
		api.WriteError(w, r, http.StatusNotFound, "presence disabled", nil)
		return
	}
	_, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	tenantID := "default"
	if scope, err := tenant.FromContext(r.Context()); err == nil && scope.TenantID != "" {
		tenantID = scope.TenantID
	}
	resource := "content:" + r.PathValue("type") + ":" + r.PathValue("id")
	w.Header().Set("Cache-Control", "no-store")
	api.WriteData(w, http.StatusOK, a.Presence.Active(tenantID, resource, user.ID), nil)
}

func (a AdminAPI) presenceLeave(w http.ResponseWriter, r *http.Request) {
	if a.Presence == nil {
		api.WriteError(w, r, http.StatusNotFound, "presence disabled", nil)
		return
	}
	_, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	tenantID := "default"
	if scope, err := tenant.FromContext(r.Context()); err == nil && scope.TenantID != "" {
		tenantID = scope.TenantID
	}
	resource := "content:" + r.PathValue("type") + ":" + r.PathValue("id")
	a.Presence.Leave(tenantID, resource, user.ID)
	w.WriteHeader(http.StatusNoContent)
}

// state moves a record along its type's state machine.
func (a AdminAPI) state(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	var input struct {
		To      string         `json:"to"`
		Version int            `json:"version"`
		Inputs  map[string]any `json:"inputs"`
	}
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	r = a.withActor(r)
	can := func(permission string) bool { return a.Can != nil && a.Can(r, permission) }
	id := r.PathValue("id")
	schema, _ := a.Service.GetSchema(r.Context(), definition.ID)
	if definition.States == nil {
		writeServiceError(w, r, collections.ErrNoStates, schema)
		return
	}
	if len(definition.Hooks) > 0 {
		current, err := a.Service.GetRecord(r.Context(), definition.ID, id)
		if err != nil {
			writeServiceError(w, r, err, schema)
			return
		}
		from, _ := current.Data[definition.States.Field].(string)
		if !a.hookGuard(w, r, definition, HookEvent{On: "transition", ID: id, From: from, To: input.To, Fields: current.Data}) {
			return
		}
	}
	var auditBefore map[string]any
	if a.Audit != nil {
		if existing, getErr := a.Service.GetRecord(r.Context(), definition.ID, id); getErr == nil {
			auditBefore = existing.Data
		}
	}
	if _, err := a.Service.TransitionWithInputs(r.Context(), definition.ID, id, input.To, input.Version, input.Inputs, can); err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	if updated, getErr := a.Service.GetRecord(r.Context(), definition.ID, id); getErr == nil && !definition.Revisions {
		a.recordContentAudit(r, "content.state", definition.ID, id, auditBefore, updated.Data)
	}
	a.current(w, r, definition.ID, id)
}
