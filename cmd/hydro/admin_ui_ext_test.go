package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func TestAdminThemeBrandingHeadMetaAndCustomCSS(t *testing.T) {
	dir := t.TempDir()
	cssPath := filepath.Join(dir, "clinic.css")
	cssBody := ":root { --primary: 175 70% 35%; }\n"
	if err := os.WriteFile(cssPath, []byte(cssBody), 0o600); err != nil {
		t.Fatal(err)
	}

	app := &serveApp{
		modules: map[string]bool{},
		cfg: config.Config{
			AdminTheme: config.AdminTheme{
				Preset:     "soft-app",
				SidebarBG:  "#f3f5f8",
				PageBG:     "#f9fafb",
				CardBG:     "#ffffff",
				Radius:     "16px",
				FontFamily: "Inter, sans-serif",
				ForceLight: true,
				CustomCSS:  cssPath,
			},
		},
	}

	rec := httptest.NewRecorder()
	app.adminBrandingHandler(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/branding", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("branding status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Data struct {
			Theme adminThemePayload `json:"theme"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	theme := payload.Data.Theme
	if theme.Preset != "soft-app" || !theme.ForceLight || theme.Radius != "16px" || theme.SidebarBG != "#f3f5f8" {
		t.Fatalf("unexpected theme payload: %+v", theme)
	}
	if !strings.HasPrefix(theme.CustomCSSURL, "/admin/custom.css?v=") {
		t.Fatalf("expected versioned custom_css_url, got %q", theme.CustomCSSURL)
	}

	meta := app.adminHeadMeta(httptest.NewRequest(http.MethodGet, "/admin", nil))
	if meta.ThemePreset != "soft-app" || !meta.ForceLight || meta.CustomCSSURL != theme.CustomCSSURL {
		t.Fatalf("unexpected head meta: %+v", meta)
	}

	cssRec := httptest.NewRecorder()
	app.adminCustomCSSHandler(cssRec, httptest.NewRequest(http.MethodGet, "/admin/custom.css", nil))
	if cssRec.Code != http.StatusOK {
		t.Fatalf("custom.css status=%d", cssRec.Code)
	}
	if ct := cssRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
		t.Fatalf("expected text/css content type, got %q", ct)
	}
	if cssRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header")
	}
	if cssRec.Body.String() != cssBody {
		t.Fatalf("unexpected css body: %q", cssRec.Body.String())
	}

	// Conditional ETag 304 check
	etag := cssRec.Header().Get("ETag")
	req304 := httptest.NewRequest(http.MethodGet, "/admin/custom.css", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	app.adminCustomCSSHandler(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec304.Code)
	}

	// Unconfigured returns 404
	emptyApp := &serveApp{}
	rec404 := httptest.NewRecorder()
	emptyApp.adminCustomCSSHandler(rec404, httptest.NewRequest(http.MethodGet, "/admin/custom.css", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when custom.css unset, got %d", rec404.Code)
	}
}

func TestResolveAdminAppShellRolesPermissionsAndExtensions(t *testing.T) {
	extApp := hydrogo.New()
	err := extApp.RegisterAdminExtension(hydrogo.AdminExtension{
		ID:   "erp-suite",
		Name: "ERP Suite",
		Assets: fstest.MapFS{
			"views/schedule.js":   &fstest.MapFile{Data: []byte("export function mount() {}")},
			"views/finance.js":    &fstest.MapFile{Data: []byte("export function mount() {}")},
			"widgets/goal.js":     &fstest.MapFile{Data: []byte("export function mount() {}")},
			"widgets/sys-pill.js": &fstest.MapFile{Data: []byte("export function mount() {}")},
		},
		Routes: []hydrogo.AdminRoute{
			{Path: "/schedule", Title: "Schedule", Entry: "views/schedule.js"},
			{Path: "/finance", Title: "Finance", Entry: "views/finance.js", Roles: []string{"admin"}},
		},
		NavItems: []hydrogo.AdminNavItem{
			{ID: "sched", Group: "Workspace", Label: "Schedule", Path: "/schedule", Icon: "calendar", BadgeKey: "open_visits", Order: 1},
			{ID: "fin", Group: "Workspace", Label: "Finance", Path: "/finance", Icon: "wallet", Permission: "admin.commerce.read", Order: 2},
		},
		Widgets: []hydrogo.AdminWidget{
			{ID: "goal", Slot: "sidebar-bottom", Entry: "widgets/goal.js", Order: 1},
			{ID: "admin-pill", Slot: "header-right", Entry: "widgets/sys-pill.js", Roles: []string{"admin"}, Order: 1},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	app := &serveApp{
		extApp:  extApp,
		modules: map[string]bool{"collections": true},
		cfg: config.Config{
			AdminApp: config.AdminApp{
				AppMode:      true,
				DefaultRoute: "/admin/schedule",
				SidebarConfig: config.AdminSidebarConfig{
					ShowCollections: []string{"clients"},
					Groups: []config.AdminSidebarGroup{{
						ID:    "workspace",
						Label: "Workspace",
						Items: []config.AdminSidebarItem{
							{ID: "dash", Label: "Today", Path: "/today", Icon: "home"},
							{ID: "audit", Label: "Audit", Path: "/audit", Permission: "admin.users.manage"},
						},
					}},
				},
				Roles: map[string]config.AdminAppRole{
					"operator": {
						DefaultRoute: "/operator-desk",
					},
				},
			},
		},
	}

	// Custom operator role gets filtered routes, nav, widgets, and role override default_route.
	operator := &auth.User{
		ID:     "u-op",
		Email:  "op@example.com",
		Role:   auth.Role("operator"),
		Active: true,
	}
	opShell := app.resolveAdminAppShell(operator)
	if opShell == nil || !opShell.AppMode {
		t.Fatalf("expected app_mode shell for operator: %+v", opShell)
	}
	if opShell.DefaultRoute != "/operator-desk" {
		t.Fatalf("expected normalized role default route /operator-desk, got %q", opShell.DefaultRoute)
	}
	if opShell.ShowSystem || !opShell.HideQuickCreate {
		t.Fatalf("expected show_system=false, hide_quick_create=true in app mode")
	}
	if len(opShell.SidebarGroups) != 1 || len(opShell.SidebarGroups[0].Items) != 2 {
		t.Fatalf("expected Today + Schedule for operator, got %+v", opShell.SidebarGroups)
	}
	if len(opShell.Extensions) != 1 || len(opShell.Extensions[0].Routes) != 1 || opShell.Extensions[0].Routes[0].Entry != "/admin/ext/erp-suite/views/schedule.js" {
		t.Fatalf("expected filtered extension routes for operator, got %+v", opShell.Extensions)
	}
	if len(opShell.Extensions[0].Widgets) != 1 || opShell.Extensions[0].Widgets[0].ID != "goal" {
		t.Fatalf("expected only non-admin widget for operator, got %+v", opShell.Extensions[0].Widgets)
	}

	// Admin gets everything and normalized base default_route (/admin/schedule -> /schedule).
	admin := &auth.User{ID: "u-admin", Email: "admin@example.com", Role: auth.RoleAdmin, Active: true}
	admShell := app.resolveAdminAppShell(admin)
	if admShell.DefaultRoute != "/schedule" {
		t.Fatalf("expected normalized /schedule default_route for admin, got %q", admShell.DefaultRoute)
	}
	if len(admShell.SidebarGroups[0].Items) != 4 {
		t.Fatalf("expected all 4 nav items for admin, got %d", len(admShell.SidebarGroups[0].Items))
	}
	if len(admShell.Extensions[0].Routes) != 2 || len(admShell.Extensions[0].Widgets) != 2 {
		t.Fatalf("expected all routes & widgets for admin, got %+v", admShell.Extensions[0])
	}

	// Extension asset route serves JS safely and rejects traversal.
	extRoutes := app.adminExtensionAssetRoutes()
	h, err := router.New(extRoutes, func(r *http.Request) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/admin/ext/erp-suite/views/schedule.js", nil))
	if jsRec.Code != http.StatusOK || !strings.Contains(jsRec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("expected 200 JS asset, got %d %q", jsRec.Code, jsRec.Header().Get("Content-Type"))
	}
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, httptest.NewRequest(http.MethodGet, "/admin/ext/erp-suite/../secret.js", nil))
	if badRec.Code != http.StatusNotFound && badRec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected 404 or 307 for traversal asset path, got %d", badRec.Code)
	}
	encodedRec := httptest.NewRecorder()
	h.ServeHTTP(encodedRec, httptest.NewRequest(http.MethodGet, "/admin/ext/erp-suite/%2e%2e/secret.js", nil))
	if encodedRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for encoded traversal asset path, got %d", encodedRec.Code)
	}
}

func TestAdminSidebarDataHandlerMergesProvidersAndIsolatesErrors(t *testing.T) {
	extApp := hydrogo.New()
	if err := extApp.AdminSidebarProvider("healthy", func(ctx context.Context, rt *hydrogo.Runtime, staff hydrogo.StaffPrincipal) (hydrogo.AdminSidebarData, error) {
		p := 72
		return hydrogo.AdminSidebarData{
			Badges: map[string]hydrogo.AdminBadge{
				"visits": {Count: 23, Tone: "info"},
				"alerts": {Count: 4, Tone: "danger"},
			},
			Queues: []hydrogo.AdminQueueGroup{
				{
					ID:    "queues",
					Title: "Work Queues",
					Items: []hydrogo.AdminQueueItem{
						{ID: "q1", Label: "Pending Approval", Count: 6, Href: "/admin/approvals", Progress: &p},
					},
				},
				{
					ID:    "admin-only",
					Title: "Admin Revenue",
					Roles: []string{"admin"},
					Items: []hydrogo.AdminQueueItem{{ID: "q2", Label: "Payouts", ValueText: "100%"}},
				},
			},
		}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := extApp.AdminSidebarProvider("panicky", func(context.Context, *hydrogo.Runtime, hydrogo.StaffPrincipal) (hydrogo.AdminSidebarData, error) {
		panic("boom")
	}); err != nil {
		t.Fatal(err)
	}
	if err := extApp.AdminSidebarProvider("failing", func(context.Context, *hydrogo.Runtime, hydrogo.StaffPrincipal) (hydrogo.AdminSidebarData, error) {
		return hydrogo.AdminSidebarData{}, errors.New("db hiccup")
	}); err != nil {
		t.Fatal(err)
	}

	app := &serveApp{extApp: extApp}

	// Unauthenticated -> 403
	unauthRec := httptest.NewRecorder()
	app.adminSidebarDataHandler(unauthRec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/sidebar-data", nil))
	if unauthRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without user, got %d", unauthRec.Code)
	}

	// Editor receives healthy provider badges + non-admin queues with tenant on context.
	editor := &auth.User{ID: "u-ed", Email: "ed@example.com", Role: auth.RoleEditor, Active: true}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/sidebar-data", nil)
	ctx := auth.WithUser(req.Context(), editor)
	ctx = tenant.WithScope(ctx, tenant.Scope{TenantID: "clinic_a"})
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	app.adminSidebarDataHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sidebar-data status=%d body=%s", rec.Code, rec.Body.String())
	}
	var res struct {
		Data hydrogo.AdminSidebarData `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Data.Badges["visits"].Count != 23 || res.Data.Badges["alerts"].Tone != "danger" {
		t.Fatalf("unexpected badges: %+v", res.Data.Badges)
	}
	if len(res.Data.Queues) != 1 || res.Data.Queues[0].ID != "queues" || res.Data.Queues[0].Items[0].Href != "/approvals" {
		t.Fatalf("expected 1 filtered queue with normalized href /approvals, got %+v", res.Data.Queues)
	}
}

func TestResolveAdminAppShellWorkspacesRoleFiltering(t *testing.T) {
	app := &serveApp{
		cfg: config.Config{
			AdminApp: config.AdminApp{
				Workspaces: []config.AdminWorkspace{
					{
						ID:           "cms",
						Label:        "Website CMS",
						AppMode:      false,
						DefaultRoute: "/dashboard",
						Roles:        []string{"admin", "editor"},
					},
					{
						ID:           "erp",
						Label:        "Operations ERP",
						AppMode:      true,
						DefaultRoute: "/content/invoices",
						Roles:        []string{"admin"},
						SidebarConfig: config.AdminSidebarConfig{
							Groups: []config.AdminSidebarGroup{
								{
									ID:    "ops",
									Label: "Operations",
									Items: []config.AdminSidebarItem{
										{ID: "inv", Label: "Invoices", Path: "/content/invoices"},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	adminUser := &auth.User{ID: "u-admin", Role: auth.RoleAdmin, Active: true}
	adminShell := app.resolveAdminAppShell(adminUser)
	if adminShell == nil || len(adminShell.Workspaces) != 2 {
		t.Fatalf("expected 2 workspaces for admin, got %+v", adminShell)
	}
	if adminShell.Workspaces[1].ID != "erp" || !adminShell.Workspaces[1].AppMode || len(adminShell.Workspaces[1].SidebarGroups) != 1 {
		t.Fatalf("unexpected erp workspace: %+v", adminShell.Workspaces[1])
	}

	editorUser := &auth.User{ID: "u-editor", Role: auth.RoleEditor, Active: true}
	editorShell := app.resolveAdminAppShell(editorUser)
	if editorShell == nil || len(editorShell.Workspaces) != 1 || editorShell.Workspaces[0].ID != "cms" {
		t.Fatalf("expected only cms workspace for editor, got %+v", editorShell)
	}
}
