package contenttypes

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/router"
)

// ContentTrashPath mounts soft-delete management outside /content/{type}/{id}
// so Go ServeMux patterns never collide with /{id}/convert/{conversion} or /{id}/state,
// and uses {trash_id} so resolve() does not inspect active records for trashed IDs.
const ContentTrashPath = "/api/v1/admin/content-trash"

func (a AdminAPI) trashRoutes(_ string) []router.Route {
	base := ContentTrashPath + "/{type}"
	entries := []struct {
		pattern string
		handler func(AdminAPI, http.ResponseWriter, *http.Request)
	}{
		{"GET " + base, AdminAPI.listTrash},
		{"POST " + base + "/{trash_id}/restore", AdminAPI.restoreTrash},
		{"DELETE " + base + "/{trash_id}", AdminAPI.purgeTrash},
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

func (a AdminAPI) listTrash(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 100 {
			limit = v
		}
	}
	items, err := a.Service.ListTrashedRecords(r.Context(), definition.ID, limit)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	if subject, restricted := a.restriction(r, definition); restricted {
		filtered := make([]collections.TrashedRecord, 0, len(items))
		for _, item := range items {
			snap, sErr := a.Service.GetTrashedSnapshot(r.Context(), definition.ID, item.ID)
			if sErr != nil {
				continue
			}
			owner, _ := snap.Data[definition.Access.Owner].(string)
			if subject != "" && owner == subject {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	if items == nil {
		items = []collections.TrashedRecord{}
	}
	api.WriteData(w, http.StatusOK, items, map[string]any{"total": len(items)})
}

func (a AdminAPI) restoreTrash(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	r = a.withActor(r)
	id := r.PathValue("trash_id")
	subject, restricted := a.restriction(r, definition)
	if restricted || definition.PeriodLock != nil {
		snap, err := a.Service.GetTrashedSnapshot(r.Context(), definition.ID, id)
		if err != nil {
			if errors.Is(err, collections.ErrTrashNotFound) {
				api.WriteError(w, r, http.StatusNotFound, "trashed record not found", nil)
				return
			}
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
		if restricted {
			owner, _ := snap.Data[definition.Access.Owner].(string)
			if subject == "" || owner != subject {
				api.WriteError(w, r, http.StatusNotFound, "trashed record not found", nil)
				return
			}
		}
		if definition.PeriodLock != nil {
			if err := a.guardPeriod(r, definition, "", snap.Data); err != nil {
				writeServiceError(w, r, err, collections.Schema{})
				return
			}
		}
	}
	rec, err := a.Service.RestoreTrashedRecord(r.Context(), definition.ID, id)
	if err != nil {
		switch {
		case errors.Is(err, collections.ErrTrashNotFound):
			api.WriteError(w, r, http.StatusNotFound, "trashed record not found", nil)
		case errors.Is(err, collections.ErrTrashConflict):
			api.WriteError(w, r, http.StatusConflict, "a record with this id already exists", nil)
		default:
			schema, _ := a.Service.GetSchema(r.Context(), definition.ID)
			a.writeRecordError(w, r, err, schema)
		}
		return
	}
	a.recordContentAudit(r, "content.restore", definition.ID, id, nil, rec.Data)
	api.WriteData(w, http.StatusOK, a.present(r, definition.ID, Flatten(rec)), nil)
}

func (a AdminAPI) purgeTrash(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	r = a.withActor(r)
	id := r.PathValue("trash_id")
	if subject, restricted := a.restriction(r, definition); restricted {
		snap, err := a.Service.GetTrashedSnapshot(r.Context(), definition.ID, id)
		if err != nil {
			if errors.Is(err, collections.ErrTrashNotFound) {
				api.WriteError(w, r, http.StatusNotFound, "trashed record not found", nil)
				return
			}
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
		owner, _ := snap.Data[definition.Access.Owner].(string)
		if subject == "" || owner != subject {
			api.WriteError(w, r, http.StatusNotFound, "trashed record not found", nil)
			return
		}
	}
	if err := a.Service.PurgeTrashedRecord(r.Context(), definition.ID, id); err != nil {
		if errors.Is(err, collections.ErrTrashNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "trashed record not found", nil)
			return
		}
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	a.recordContentAudit(r, "content.purge", definition.ID, id, nil, nil)
	w.WriteHeader(http.StatusNoContent)
}
