package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/assetintegrity"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const maxAdminCustomCSSBytes = 256 << 10 // 256 KiB

type adminThemePayload struct {
	Preset       string `json:"preset,omitempty"`
	SidebarBG    string `json:"sidebar_bg,omitempty"`
	PageBG       string `json:"page_bg,omitempty"`
	CardBG       string `json:"card_bg,omitempty"`
	Radius       string `json:"radius,omitempty"`
	FontFamily   string `json:"font_family,omitempty"`
	ForceLight   bool   `json:"force_light,omitempty"`
	CustomCSSURL string `json:"custom_css_url,omitempty"`
}

type adminAppShell struct {
	AppMode         bool                     `json:"app_mode"`
	DefaultRoute    string                   `json:"default_route,omitempty"`
	HideQuickCreate bool                     `json:"hide_quick_create,omitempty"`
	ShowSystem      bool                     `json:"show_system"`
	SidebarGroups   []adminAppSidebarGroup   `json:"sidebar_groups,omitempty"`
	ShowCollections []string                 `json:"show_collections,omitempty"`
	Extensions      []adminExtensionManifest `json:"extensions,omitempty"`
	HasSidebarData  bool                     `json:"has_sidebar_data,omitempty"`
	Workspaces      []adminAppWorkspace      `json:"workspaces,omitempty"`
	Dashboards      []adminDashboardSummary  `json:"dashboards,omitempty"`
}

type adminDashboardSummary struct {
	ID           string            `json:"id"`
	Title        string            `json:"title"`
	Titles       map[string]string `json:"titles,omitempty"`
	Description  string            `json:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	Icon         string            `json:"icon,omitempty"`
	Path         string            `json:"path"`
	WidgetCount  int               `json:"widget_count"`
}

type adminAppWorkspace struct {
	ID              string                 `json:"id"`
	Label           string                 `json:"label"`
	Labels          map[string]string      `json:"labels,omitempty"`
	Icon            string                 `json:"icon,omitempty"`
	AppMode         bool                   `json:"app_mode"`
	DefaultRoute    string                 `json:"default_route,omitempty"`
	HideQuickCreate bool                   `json:"hide_quick_create,omitempty"`
	ShowSystem      bool                   `json:"show_system"`
	SidebarGroups   []adminAppSidebarGroup `json:"sidebar_groups,omitempty"`
	ShowCollections []string               `json:"show_collections,omitempty"`
}

type adminAppSidebarGroup struct {
	ID          string                `json:"id"`
	Label       string                `json:"label"`
	Labels      map[string]string     `json:"labels,omitempty"`
	Collapsible bool                  `json:"collapsible,omitempty"`
	Items       []adminAppSidebarItem `json:"items"`
}

type adminAppSidebarItem struct {
	ID       string            `json:"id"`
	Label    string            `json:"label"`
	Labels   map[string]string `json:"labels,omitempty"`
	Path     string            `json:"path"`
	Icon     string            `json:"icon,omitempty"`
	BadgeKey string            `json:"badge_key,omitempty"`
	Order    int               `json:"order,omitempty"`
}

type adminExtensionManifest struct {
	ID      string                        `json:"id"`
	Name    string                        `json:"name"`
	Routes  []adminExtensionRoutePayload  `json:"routes,omitempty"`
	Widgets []adminExtensionWidgetPayload `json:"widgets,omitempty"`
}

type adminExtensionRoutePayload struct {
	Path  string `json:"path"`
	Title string `json:"title,omitempty"`
	Entry string `json:"entry"`
}

type adminExtensionWidgetPayload struct {
	ID    string `json:"id"`
	Slot  string `json:"slot"`
	Entry string `json:"entry"`
	Order int    `json:"order,omitempty"`
}

func (a *serveApp) resolveAdminTheme() *adminThemePayload {
	if a == nil || a.cfg.AdminTheme.IsZero() {
		return nil
	}
	t := a.cfg.AdminTheme
	out := &adminThemePayload{
		Preset:     strings.ToLower(strings.TrimSpace(t.Preset)),
		SidebarBG:  strings.TrimSpace(t.SidebarBG),
		PageBG:     strings.TrimSpace(t.PageBG),
		CardBG:     strings.TrimSpace(t.CardBG),
		Radius:     strings.TrimSpace(t.Radius),
		FontFamily: strings.TrimSpace(t.FontFamily),
		ForceLight: t.ForceLight,
	}
	if cssPath := strings.TrimSpace(t.CustomCSS); cssPath != "" {
		out.CustomCSSURL = a.customCSSURL(cssPath)
	}
	return out
}

func (a *serveApp) customCSSURL(cssPath string) string {
	data, _, err := readBoundedCSSFile(cssPath)
	if err != nil {
		return "/admin/custom.css"
	}
	sum := sha256.Sum256(data)
	return "/admin/custom.css?v=" + hex.EncodeToString(sum[:4])
}

func readBoundedCSSFile(rawPath string) ([]byte, string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(rawPath))
	if cleaned == "" || cleaned == "." || strings.ToLower(filepath.Ext(cleaned)) != ".css" {
		return nil, "", errors.New("custom css file not configured")
	}
	for _, seg := range strings.Split(strings.ReplaceAll(cleaned, "\\", "/"), "/") {
		if seg == ".." {
			return nil, "", errors.New("invalid custom css path")
		}
	}
	f, err := os.Open(cleaned) // #nosec G304 -- operator-configured admin_theme.custom_css validated on config load
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAdminCustomCSSBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxAdminCustomCSSBytes {
		return nil, "", fmt.Errorf("custom css exceeds %d bytes", maxAdminCustomCSSBytes)
	}
	sum := sha256.Sum256(data)
	return data, `"` + hex.EncodeToString(sum[:8]) + `"`, nil
}

func (a *serveApp) adminCustomCSSHandler(w http.ResponseWriter, r *http.Request) {
	if a == nil || strings.TrimSpace(a.cfg.AdminTheme.CustomCSS) == "" {
		api.WriteError(w, r, http.StatusNotFound, "custom css is not configured", nil)
		return
	}
	data, etag, err := readBoundedCSSFile(a.cfg.AdminTheme.CustomCSS)
	if err != nil {
		if os.IsNotExist(err) {
			api.WriteError(w, r, http.StatusNotFound, "custom css file not found", nil)
			return
		}
		api.WriteError(w, r, http.StatusRequestEntityTooLarge, err.Error(), nil)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) // #nosec G705 -- served with text/css and X-Content-Type-Options: nosniff
}

func (a *serveApp) resolveAdminAppShell(user *auth.User) *adminAppShell {
	ctx := context.Background()
	if a != nil && a.ctx != nil {
		ctx = a.ctx
	}
	return a.resolveAdminAppShellContext(ctx, user)
}

func (a *serveApp) resolveAdminAppShellContext(ctx context.Context, user *auth.User) *adminAppShell {
	if a == nil || user == nil || !user.Active {
		return nil
	}
	cfg := a.cfg.AdminApp
	appMode := cfg.AppMode
	defaultRoute := normalizeAdminSubRoute(cfg.DefaultRoute)

	hideQuickCreate := appMode
	hideQuickCreateExplicit := cfg.HideQuickCreate != nil
	if cfg.HideQuickCreate != nil {
		hideQuickCreate = *cfg.HideQuickCreate
	}
	showSystem := !appMode
	showSystemExplicit := cfg.ShowSystem != nil
	if cfg.ShowSystem != nil {
		showSystem = *cfg.ShowSystem
	}
	sidebarCfg := cfg.SidebarConfig

	if roleOverride, ok := findRoleAppOverride(cfg.Roles, string(user.Role)); ok {
		if roleOverride.AppMode != nil {
			appMode = *roleOverride.AppMode
			if !hideQuickCreateExplicit && roleOverride.HideQuickCreate == nil {
				hideQuickCreate = appMode
			}
			if !showSystemExplicit && roleOverride.ShowSystem == nil {
				showSystem = !appMode
			}
		}
		if normalized := normalizeAdminSubRoute(roleOverride.DefaultRoute); normalized != "" {
			defaultRoute = normalized
		}
		if roleOverride.HideQuickCreate != nil {
			hideQuickCreate = *roleOverride.HideQuickCreate
		}
		if roleOverride.ShowSystem != nil {
			showSystem = *roleOverride.ShowSystem
		}
		if roleOverride.SidebarConfig != nil {
			sidebarCfg = *roleOverride.SidebarConfig
		}
	}

	var groups []adminAppSidebarGroup
	groupIndexByID := make(map[string]int)
	groupIndexByLabel := make(map[string]int)

	appendGroupItem := func(groupID, groupLabel string, collapsible bool, item adminAppSidebarItem) {
		idKey := strings.ToLower(strings.TrimSpace(groupID))
		lblKey := strings.ToLower(strings.TrimSpace(groupLabel))
		if idKey == "" && lblKey == "" {
			idKey = "extensions"
			lblKey = "extensions"
			groupLabel = "Extensions"
		}
		idx := -1
		if idKey != "" {
			if found, ok := groupIndexByID[idKey]; ok {
				idx = found
			}
		}
		if idx < 0 && lblKey != "" {
			if found, ok := groupIndexByLabel[lblKey]; ok {
				idx = found
			}
		}
		if idx < 0 {
			idx = len(groups)
			id := strings.TrimSpace(groupID)
			if id == "" {
				id = lblKey
			}
			groups = append(groups, adminAppSidebarGroup{
				ID:          id,
				Label:       groupLabel,
				Collapsible: collapsible,
			})
			if idKey != "" {
				groupIndexByID[idKey] = idx
			}
			if lblKey != "" {
				groupIndexByLabel[lblKey] = idx
			}
		}
		groups[idx].Items = append(groups[idx].Items, item)
	}

	for gi, g := range sidebarCfg.Groups {
		gid := strings.TrimSpace(g.ID)
		if gid == "" {
			gid = fmt.Sprintf("group-%d", gi)
		}
		for ii, item := range g.Items {
			if !adminRoleMatches(user, item.Roles) || !adminUserHasPermission(user, item.Permission) {
				continue
			}
			routePath := normalizeAdminSubRoute(item.Path)
			if routePath == "" {
				continue
			}
			id := strings.TrimSpace(item.ID)
			if id == "" {
				id = fmt.Sprintf("%s-item-%d", gid, ii)
			}
			appendGroupItem(gid, strings.TrimSpace(g.Label), g.Collapsible, adminAppSidebarItem{
				ID:       id,
				Label:    strings.TrimSpace(item.Label),
				Labels:   item.Labels,
				Path:     routePath,
				Icon:     strings.TrimSpace(item.Icon),
				BadgeKey: strings.TrimSpace(item.BadgeKey),
				Order:    ii,
			})
			if len(g.Labels) > 0 && len(groups) > 0 {
				groups[len(groups)-1].Labels = g.Labels
			}
		}
	}

	var extensions []adminExtensionManifest
	for _, ext := range a.extensionApp().AdminExtensions() {
		var routes []adminExtensionRoutePayload
		for _, r := range ext.Routes {
			if !adminRoleMatches(user, r.Roles) || !adminUserHasPermission(user, r.Permission) {
				continue
			}
			routes = append(routes, adminExtensionRoutePayload{
				Path:  normalizeAdminSubRoute(r.Path),
				Title: r.Title,
				Entry: fmt.Sprintf("/admin/ext/%s/%s", ext.ID, strings.TrimLeft(r.Entry, "/")),
			})
		}
		var widgets []adminExtensionWidgetPayload
		for _, w := range ext.Widgets {
			if !adminRoleMatches(user, w.Roles) || !adminUserHasPermission(user, w.Permission) {
				continue
			}
			widgets = append(widgets, adminExtensionWidgetPayload{
				ID:    w.ID,
				Slot:  w.Slot,
				Entry: fmt.Sprintf("/admin/ext/%s/%s", ext.ID, strings.TrimLeft(w.Entry, "/")),
				Order: w.Order,
			})
		}
		sort.SliceStable(widgets, func(i, j int) bool {
			return widgets[i].Order < widgets[j].Order
		})

		navItems := append([]hydrogo.AdminNavItem(nil), ext.NavItems...)
		sort.SliceStable(navItems, func(i, j int) bool {
			return navItems[i].Order < navItems[j].Order
		})
		for ni, n := range navItems {
			if !adminRoleMatches(user, n.Roles) || !adminUserHasPermission(user, n.Permission) {
				continue
			}
			id := n.ID
			if id == "" {
				id = fmt.Sprintf("%s-nav-%d", ext.ID, ni)
			}
			grp := n.Group
			if grp == "" {
				grp = ext.Name
			}
			appendGroupItem("", grp, false, adminAppSidebarItem{
				ID:       id,
				Label:    n.Label,
				Path:     normalizeAdminSubRoute(n.Path),
				Icon:     n.Icon,
				BadgeKey: n.BadgeKey,
				Order:    n.Order,
			})
		}

		if len(routes) > 0 || len(widgets) > 0 {
			extensions = append(extensions, adminExtensionManifest{
				ID:      ext.ID,
				Name:    ext.Name,
				Routes:  routes,
				Widgets: widgets,
			})
		}
	}

	hasSidebarData := len(a.extensionApp().AdminSidebarProviders()) > 0 || a.modules["workflows"]
	var showCols []string
	for _, c := range sidebarCfg.ShowCollections {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			showCols = append(showCols, trimmed)
		}
	}

	workspaces := resolveAdminAppWorkspaces(cfg.Workspaces, user)
	dashboards := a.visibleDashboardSummaries(ctx, user)
	if !appMode && defaultRoute == "" && len(groups) == 0 && len(showCols) == 0 && len(extensions) == 0 && !hasSidebarData && len(workspaces) == 0 && len(dashboards) == 0 {
		return nil
	}

	return &adminAppShell{
		AppMode:         appMode,
		DefaultRoute:    defaultRoute,
		HideQuickCreate: hideQuickCreate,
		ShowSystem:      showSystem,
		SidebarGroups:   groups,
		ShowCollections: showCols,
		Extensions:      extensions,
		HasSidebarData:  hasSidebarData,
		Workspaces:      workspaces,
		Dashboards:      dashboards,
	}
}

func resolveAdminAppWorkspaces(configured []config.AdminWorkspace, user *auth.User) []adminAppWorkspace {
	if len(configured) == 0 || user == nil {
		return nil
	}
	var out []adminAppWorkspace
	for _, ws := range configured {
		if !adminRoleMatches(user, ws.Roles) || !adminUserHasPermission(user, ws.Permission) {
			continue
		}
		hideQuickCreate := ws.AppMode
		if ws.HideQuickCreate != nil {
			hideQuickCreate = *ws.HideQuickCreate
		}
		showSystem := !ws.AppMode
		if ws.ShowSystem != nil {
			showSystem = *ws.ShowSystem
		}
		var groups []adminAppSidebarGroup
		for gi, grp := range ws.SidebarConfig.Groups {
			var items []adminAppSidebarItem
			for ii, it := range grp.Items {
				if !adminRoleMatches(user, it.Roles) || !adminUserHasPermission(user, it.Permission) {
					continue
				}
				itemID := strings.TrimSpace(it.ID)
				if itemID == "" {
					itemID = fmt.Sprintf("ws-%s-item-%d-%d", ws.ID, gi, ii)
				}
				items = append(items, adminAppSidebarItem{
					ID:       itemID,
					Label:    strings.TrimSpace(it.Label),
					Labels:   it.Labels,
					Path:     normalizeAdminSubRoute(it.Path),
					Icon:     strings.TrimSpace(it.Icon),
					BadgeKey: strings.TrimSpace(it.BadgeKey),
				})
			}
			if len(items) == 0 {
				continue
			}
			groupID := strings.TrimSpace(grp.ID)
			if groupID == "" {
				groupID = fmt.Sprintf("ws-%s-group-%d", ws.ID, gi)
			}
			groups = append(groups, adminAppSidebarGroup{
				ID:          groupID,
				Label:       strings.TrimSpace(grp.Label),
				Labels:      grp.Labels,
				Collapsible: grp.Collapsible,
				Items:       items,
			})
		}
		var showCols []string
		for _, c := range ws.SidebarConfig.ShowCollections {
			if trimmed := strings.TrimSpace(c); trimmed != "" {
				showCols = append(showCols, trimmed)
			}
		}
		out = append(out, adminAppWorkspace{
			ID:              strings.TrimSpace(ws.ID),
			Label:           strings.TrimSpace(ws.Label),
			Labels:          ws.Labels,
			Icon:            strings.TrimSpace(ws.Icon),
			AppMode:         ws.AppMode,
			DefaultRoute:    normalizeAdminSubRoute(ws.DefaultRoute),
			HideQuickCreate: hideQuickCreate,
			ShowSystem:      showSystem,
			SidebarGroups:   groups,
			ShowCollections: showCols,
		})
	}
	return out
}

func findRoleAppOverride(roles map[string]config.AdminAppRole, role string) (config.AdminAppRole, bool) {
	if len(roles) == 0 {
		return config.AdminAppRole{}, false
	}
	if exact, ok := roles[role]; ok {
		return exact, true
	}
	lower := strings.ToLower(strings.TrimSpace(role))
	for k, v := range roles {
		if strings.ToLower(strings.TrimSpace(k)) == lower {
			return v, true
		}
	}
	return config.AdminAppRole{}, false
}

func (a *serveApp) adminSidebarDataHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	w.Header().Set("Cache-Control", "no-store")

	providers := a.extensionApp().AdminSidebarProviders()
	result := hydrogo.AdminSidebarData{
		Badges: make(map[string]hydrogo.AdminBadge),
	}
	if a.modules["workflows"] && a.workflowEngine != nil {
		if pendingApprovals := a.countEligiblePendingApprovals(r.Context(), user); pendingApprovals > 0 {
			result.Badges["approvals"] = hydrogo.AdminBadge{
				Count: pendingApprovals,
				Tone:  "warning",
			}
		}
	}
	if len(providers) == 0 {
		api.WriteData(w, http.StatusOK, result, nil)
		return
	}

	ctx := r.Context()
	if scope, err := tenant.FromContext(ctx); err == nil && scope.TenantID != "" {
		ctx = hydrogo.WithTenantIDContext(ctx, scope.TenantID)
	}
	rt := a.extensionRuntime()
	staff := hydrogo.StaffPrincipal{
		ID:    user.ID,
		Email: user.Email,
		Role:  string(user.Role),
	}

	for _, p := range providers {
		data, err := a.callSidebarProviderSafely(ctx, p, rt, staff)
		if err != nil {
			if a.logger != nil {
				a.logger.WarnContext(ctx, "admin sidebar provider failed", "provider", p.Name, "error", err)
			}
			continue
		}
		for k, badge := range data.Badges {
			key := strings.TrimSpace(k)
			if key == "" {
				continue
			}
			result.Badges[key] = badge
		}
		for _, q := range data.Queues {
			if !adminRoleMatches(user, q.Roles) || !adminUserHasPermission(user, q.Permission) {
				continue
			}
			slot := strings.ToLower(strings.TrimSpace(q.Slot))
			if slot != "header-right" {
				slot = "sidebar-bottom"
			}
			items := make([]hydrogo.AdminQueueItem, 0, len(q.Items))
			for _, item := range q.Items {
				cp := item
				if cp.Href != "" {
					cp.Href = normalizeAdminSubRoute(cp.Href)
				}
				if cp.Progress != nil {
					pVal := *cp.Progress
					if pVal < 0 {
						pVal = 0
					} else if pVal > 100 {
						pVal = 100
					}
					cp.Progress = &pVal
				}
				items = append(items, cp)
			}
			if len(items) == 0 {
				continue
			}
			result.Queues = append(result.Queues, hydrogo.AdminQueueGroup{
				ID:    q.ID,
				Title: q.Title,
				Slot:  slot,
				Items: items,
			})
		}
	}

	api.WriteData(w, http.StatusOK, result, nil)
}

func (a *serveApp) callSidebarProviderSafely(ctx context.Context, p hydrogo.NamedAdminSidebarProvider, rt *hydrogo.Runtime, staff hydrogo.StaffPrincipal) (data hydrogo.AdminSidebarData, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("panic: %v", rec)
		}
	}()
	return p.Provide(ctx, rt, staff)
}

func (a *serveApp) adminExtensionAssetRoutes() []router.Route {
	var routes []router.Route
	if a == nil {
		return nil
	}
	if strings.TrimSpace(a.cfg.AdminTheme.CustomCSS) != "" {
		routes = append(routes, router.Route{
			Pattern: "GET /admin/custom.css",
			Access:  router.Public,
			Handler: http.HandlerFunc(a.adminCustomCSSHandler),
		})
	}
	assetsByID := make(map[string]fs.FS)
	for _, ext := range a.extensionApp().AdminExtensions() {
		if ext.Assets != nil {
			assetsByID[ext.ID] = ext.Assets
		}
	}
	if len(assetsByID) > 0 {
		routes = append(routes, router.Route{
			Pattern: "GET /admin/ext/{extID}/{file...}",
			Access:  router.Public,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				extID := strings.TrimSpace(r.PathValue("extID"))
				assets, ok := assetsByID[extID]
				if !ok {
					http.NotFound(w, r)
					return
				}
				rawFile := strings.TrimPrefix(r.PathValue("file"), "/")
				if rawFile == "" || strings.ContainsAny(rawFile, "\\\x00") {
					http.NotFound(w, r)
					return
				}
				for _, seg := range strings.Split(rawFile, "/") {
					if seg == ".." || seg == "." {
						http.NotFound(w, r)
						return
					}
				}
				clean := path.Clean(rawFile)
				if clean == "." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
					http.NotFound(w, r)
					return
				}
				data, err := fs.ReadFile(assets, clean)
				if err != nil {
					http.NotFound(w, r)
					return
				}
				contentType := extAssetContentType(clean)
				sum := sha256.Sum256(data)
				etag := `"` + hex.EncodeToString(sum[:8]) + `"`
				if rejected, reason := a.verifyExtensionAsset(extID, clean, data); rejected {
					if a.logger != nil {
						a.logger.WarnContext(r.Context(), "admin extension asset refused", "extension", extID, "file", clean, "reason", reason)
					}
					http.Error(w, "extension asset failed integrity verification", http.StatusForbidden)
					return
				}
				w.Header().Set("Content-Type", contentType)
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("ETag", etag)
				if r.Header.Get("If-None-Match") == etag {
					w.WriteHeader(http.StatusNotModified)
					return
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data) // #nosec G705 -- served from embedded extension fs.FS with X-Content-Type-Options: nosniff
			}),
		})
	}
	return routes
}

// verifyExtensionAsset applies admin_extension_integrity to one served file.
// Off by default, so an unpinned extension loads exactly as before.
func (a *serveApp) verifyExtensionAsset(extID, file string, data []byte) (bool, string) {
	if a == nil {
		return false, ""
	}
	policy := a.cfg.AdminExtensionIntegrity
	if !policy.Enabled {
		return false, ""
	}
	want, has := policy.Lookup(extID, file)
	if !has {
		if policy.Rejects(false) {
			return true, "no sha256 hash configured (strict mode)"
		}
		return false, ""
	}
	if err := assetintegrity.Verify(want, data); err != nil {
		return true, err.Error()
	}
	return false, ""
}

func extAssetContentType(clean string) string {
	switch strings.ToLower(path.Ext(clean)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".woff2":
		return "font/woff2"
	default:
		if detected := mime.TypeByExtension(path.Ext(clean)); detected != "" {
			return detected
		}
		return "application/octet-stream"
	}
}

func normalizeAdminSubRoute(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	p = strings.TrimPrefix(p, "/admin")
	if p == "" || !strings.HasPrefix(p, "/") {
		p = "/" + strings.TrimLeft(p, "/")
	}
	return p
}

func adminRoleMatches(user *auth.User, roles []string) bool {
	if len(roles) == 0 {
		return true
	}
	if user == nil {
		return false
	}
	userRole := strings.ToLower(strings.TrimSpace(string(user.Role)))
	for _, r := range roles {
		if strings.ToLower(strings.TrimSpace(r)) == userRole {
			return true
		}
	}
	return false
}

func adminUserHasPermission(user *auth.User, perm string) bool {
	p := strings.TrimSpace(perm)
	if p == "" {
		return true
	}
	if user == nil || !user.Active {
		return false
	}
	if user.Role == auth.RoleAdmin || auth.Can(user, p) {
		return true
	}
	if res, act, ok := strings.Cut(p, ":"); ok && res != "" && act != "" {
		return auth.CanResource(user, res, act)
	}
	return false
}
