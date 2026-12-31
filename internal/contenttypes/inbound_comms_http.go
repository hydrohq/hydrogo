package contenttypes

import (
	"errors"
	"net/http"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/router"
)

func (a AdminAPI) inboundCommRoutes() []router.Route {
	return []router.Route{
		{
			Pattern: "POST /api/v1/admin/comms/inbound",
			Access:  router.Protected,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.forRequest(r).ingestInboundComm(w, r)
			}),
		},
	}
}

func (a AdminAPI) ingestInboundComm(w http.ResponseWriter, r *http.Request) {
	if a.Authorize == nil || !a.Authorize(r, true) {
		user := auth.UserFromContext(r.Context())
		if user == nil || user.Role != auth.RoleAdmin {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return
		}
	}
	if a.InboundComms == nil {
		api.WriteError(w, r, http.StatusNotImplemented, "inbound communications are not configured", nil)
		return
	}
	var req InboundCommRequest
	if !api.DecodeJSON(w, r, &req, maxBodyBytes) {
		return
	}
	allDefs := a.types()
	allowedDefs := make([]Definition, 0, len(allDefs))
	allowedByID := make(map[string]Definition, len(allDefs))
	for _, def := range allDefs {
		if a.allowed(r, def, true, true) {
			allowedDefs = append(allowedDefs, def)
			allowedByID[def.ID] = def
		}
	}
	if req.CollectionID != "" {
		def, ok := allowedByID[req.CollectionID]
		if !ok {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return
		}
		if req.RecordID != "" {
			if subject, restricted := a.restriction(r, def); restricted && !a.owns(r.Context(), def, subject, req.RecordID) {
				api.WriteError(w, r, http.StatusNotFound, "target record not found", nil)
				return
			}
		}
	}
	matches, err := a.InboundComms.Ingest(r.Context(), a.Service, allowedDefs, req)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidInboundComm):
			api.WriteError(w, r, http.StatusBadRequest, "invalid inbound communication payload", nil)
		case errors.Is(err, collections.ErrRecordNotFound):
			api.WriteError(w, r, http.StatusNotFound, "target record not found", nil)
		default:
			api.WriteError(w, r, http.StatusInternalServerError, "failed to ingest inbound communication", nil)
		}
		return
	}
	api.WriteData(w, http.StatusOK, map[string]any{
		"matched": matches,
		"count":   len(matches),
	}, nil)
}
