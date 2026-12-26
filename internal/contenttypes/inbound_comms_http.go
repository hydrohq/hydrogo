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
	matches, err := a.InboundComms.Ingest(r.Context(), a.Service, a.types(), req)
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
