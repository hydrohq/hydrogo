package contenttypes

import (
	"errors"
	"net/http"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/router"
)

func (a AdminAPI) favoriteRoutes() []router.Route {
	if a.Favorites == nil {
		return nil
	}
	return []router.Route{
		{
			Pattern: "GET /api/v1/admin/favorites",
			Access:  router.Protected,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.forRequest(r).listFavorites(w, r)
			}),
		},
		{
			Pattern: "POST /api/v1/admin/favorites",
			Access:  router.Protected,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.forRequest(r).upsertFavorite(w, r)
			}),
		},
		{
			Pattern: "DELETE /api/v1/admin/favorites/{fav_id}",
			Access:  router.Protected,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.forRequest(r).deleteFavorite(w, r)
			}),
		},
	}
}

func favoriteOwner(r *http.Request) string {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		return ""
	}
	return user.ID
}

func (a AdminAPI) listFavorites(w http.ResponseWriter, r *http.Request) {
	owner := favoriteOwner(r)
	if owner == "" {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	items, err := a.Favorites.List(r.Context(), owner)
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "failed to load favorites", nil)
		return
	}
	api.WriteData(w, http.StatusOK, items, map[string]any{"total": len(items)})
}

func (a AdminAPI) upsertFavorite(w http.ResponseWriter, r *http.Request) {
	owner := favoriteOwner(r)
	if owner == "" {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	var input Favorite
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	item, created, err := a.Favorites.Upsert(r.Context(), owner, input)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidFavorite):
			api.WriteError(w, r, http.StatusBadRequest, "invalid favorite", nil)
		case errors.Is(err, ErrFavoriteLimit):
			api.WriteError(w, r, http.StatusConflict, "favorite limit reached", nil)
		default:
			api.WriteError(w, r, http.StatusInternalServerError, "failed to save favorite", nil)
		}
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	api.WriteData(w, status, item, nil)
}

func (a AdminAPI) deleteFavorite(w http.ResponseWriter, r *http.Request) {
	owner := favoriteOwner(r)
	if owner == "" {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	if err := a.Favorites.Delete(r.Context(), owner, r.PathValue("fav_id")); err != nil {
		if errors.Is(err, ErrFavoriteNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "favorite not found", nil)
			return
		}
		api.WriteError(w, r, http.StatusInternalServerError, "failed to delete favorite", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
