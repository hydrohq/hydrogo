package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

func (a *serveApp) resolveDashboardsDir() string {
	dir := strings.TrimSpace(a.cfg.DashboardsDir)
	if dir == "" {
		dir = "dashboards"
	}
	if !filepath.IsAbs(dir) && a.opts.runtime.configPath != nil {
		if cfgPath := strings.TrimSpace(*a.opts.runtime.configPath); cfgPath != "" {
			candidate := filepath.Join(filepath.Dir(cfgPath), dir)
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				return candidate
			}
		}
	}
	return dir
}

func (a *serveApp) loadDashboards() error {
	if a == nil {
		return nil
	}
	fromDir, err := config.LoadDashboardsDir(a.resolveDashboardsDir())
	if err != nil {
		return err
	}
	merged := make([]config.DashboardConfig, 0, len(a.cfg.AdminApp.Dashboards)+len(fromDir))
	for _, d := range a.cfg.AdminApp.Dashboards {
		merged = append(merged, config.NormalizeDashboard(d))
	}
	merged = append(merged, fromDir...)
	if err := config.ValidateDashboards(merged); err != nil {
		return err
	}
	a.dashboards = merged
	return nil
}

func (a *serveApp) activeDashboards() []config.DashboardConfig {
	if a == nil {
		return nil
	}
	if len(a.dashboards) > 0 {
		return a.dashboards
	}
	if len(a.cfg.AdminApp.Dashboards) == 0 {
		return nil
	}
	out := make([]config.DashboardConfig, 0, len(a.cfg.AdminApp.Dashboards))
	for _, d := range a.cfg.AdminApp.Dashboards {
		out = append(out, config.NormalizeDashboard(d))
	}
	return out
}

func (a *serveApp) filterDashboardForUser(ctx context.Context, user *auth.User, d config.DashboardConfig) (config.DashboardConfig, bool, bool) {
	if user == nil || !user.Active {
		return config.DashboardConfig{}, false, false
	}
	if !adminRoleMatches(user, d.Roles) || !adminUserHasPermission(user, d.Permission) {
		return config.DashboardConfig{}, false, false
	}

	defs := a.contentTypesForContext(ctx)
	byID := make(map[string]contenttypes.Definition, len(defs))
	for _, def := range defs {
		byID[def.ID] = def
	}

	filtered := d
	filtered.Widgets = make([]config.DashboardWidget, 0, len(d.Widgets))
	for _, w := range d.Widgets {
		if !adminRoleMatches(user, w.Roles) || !adminUserHasPermission(user, w.Permission) {
			continue
		}
		def, ok := byID[w.Collection]
		if !ok {
			continue
		}
		if !dashboardUserCanReadCollection(user, def) {
			continue
		}
		if w.Field != "" && !dashboardUserCanReadField(user, def, w.Field) {
			continue
		}
		if w.GroupBy != "" && w.GroupBy != "created_at" && w.GroupBy != "updated_at" && !dashboardUserCanReadField(user, def, w.GroupBy) {
			continue
		}
		dateField := w.DateField
		if dateField == "" {
			dateField = d.DateField
		}
		if dateField != "" && dateField != "created_at" && dateField != "updated_at" && !dashboardUserCanReadField(user, def, dateField) {
			continue
		}
		filtersAllowed := true
		for filterField := range w.Filters {
			if filterField == "id" || filterField == "status" || filterField == "locale" || filterField == "created_at" || filterField == "updated_at" {
				continue
			}
			if !dashboardUserCanReadField(user, def, filterField) {
				filtersAllowed = false
				break
			}
		}
		if !filtersAllowed {
			continue
		}
		filtered.Widgets = append(filtered.Widgets, w)
	}
	return filtered, true, len(filtered.Widgets) > 0
}

func dashboardUserCanReadCollection(user *auth.User, def contenttypes.Definition) bool {
	if user == nil || !user.Active {
		return false
	}
	if perm := strings.TrimSpace(def.Permissions.For(false)); perm != "" {
		return auth.Can(user, perm)
	}
	if user.Role == auth.RoleAdmin {
		return true
	}
	if user.Role != auth.RoleEditor && user.Role != auth.RoleViewer {
		return auth.CanResource(user, "collection:"+def.ID, "read") ||
			auth.CanResource(user, "collection:*", "read") ||
			auth.CanResource(user, "*", "read")
	}
	return auth.Can(user, auth.PermissionContentRead)
}

func dashboardUserCanReadField(user *auth.User, def contenttypes.Definition, fieldID string) bool {
	if user == nil || !user.Active {
		return false
	}
	for _, f := range def.Fields {
		if f.Kind == "lines" {
			if fieldID == f.RollupField || fieldID == f.NetRollupField || fieldID == f.TaxRollupField || fieldID == f.WithholdingRollupField {
				if (f.Permission != "" && !auth.Can(user, f.Permission)) || (f.ReadPermission != "" && !auth.Can(user, f.ReadPermission)) {
					return false
				}
			}
		}
	}
	for _, f := range def.Fields {
		if f.ID != fieldID {
			continue
		}
		if f.Permission != "" && !auth.Can(user, f.Permission) {
			return false
		}
		if f.ReadPermission != "" && !auth.Can(user, f.ReadPermission) {
			return false
		}
		return true
	}
	return false
}

func (a *serveApp) visibleDashboardSummaries(ctx context.Context, user *auth.User) []adminDashboardSummary {
	all := a.activeDashboards()
	if len(all) == 0 || user == nil || !user.Active {
		return nil
	}
	out := make([]adminDashboardSummary, 0, len(all))
	for _, d := range all {
		filtered, allowed, hasWidgets := a.filterDashboardForUser(ctx, user, d)
		if !allowed || !hasWidgets {
			continue
		}
		out = append(out, adminDashboardSummary{
			ID:           filtered.ID,
			Title:        filtered.Title,
			Titles:       filtered.Titles,
			Description:  filtered.Description,
			Descriptions: filtered.Descriptions,
			Icon:         filtered.Icon,
			Path:         "/dashboards/" + filtered.ID,
			WidgetCount:  len(filtered.Widgets),
		})
	}
	return out
}

func (a *serveApp) adminDashboardsListHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusUnauthorized, "unauthorized", nil)
		return
	}
	items := a.visibleDashboardSummaries(r.Context(), user)
	if items == nil {
		items = []adminDashboardSummary{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{"dashboards": items}, nil)
}

func (a *serveApp) adminDashboardGetHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusUnauthorized, "unauthorized", nil)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "dashboard id is required", nil)
		return
	}
	for _, d := range a.activeDashboards() {
		if d.ID != id {
			continue
		}
		filtered, allowed, hasWidgets := a.filterDashboardForUser(r.Context(), user, d)
		if !allowed || !hasWidgets {
			api.WriteError(w, r, http.StatusForbidden, "you are not authorized to view this dashboard", nil)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		api.WriteData(w, http.StatusOK, map[string]any{"dashboard": filtered}, nil)
		return
	}
	api.WriteError(w, r, http.StatusNotFound, "dashboard not found", nil)
}
