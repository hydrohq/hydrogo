package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdminThemeAndAppConfigLoadAndValidate(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	raw := `
database:
  dsn: "./test.db"
admin_theme:
  preset: soft-app
  sidebar_bg: "#f4f6f9"
  page_bg: "#f9fafb"
  card_bg: "#ffffff"
  radius: 16px
  font_family: "Inter, system-ui, sans-serif"
  force_light: true
  custom_css: "theme/custom.css"
admin_app:
  app_mode: true
  default_route: /calendar
  hide_quick_create: true
  show_system: false
  sidebar_config:
    show_collections: ["patients"]
    groups:
      - id: ops
        label: Operations
        collapsible: true
        items:
          - id: cal
            label: Calendar
            path: /calendar
            icon: calendar
            badge_key: pending_visits
            permission: admin.content.read
            roles: ["admin", "operator"]
  roles:
    operator:
      app_mode: true
      default_route: /rooms
`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath, nil, Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatalf("Load valid config: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate valid config: %v", err)
	}
	if cfg.AdminTheme.Preset != "soft-app" || !cfg.AdminTheme.ForceLight || cfg.AdminTheme.Radius != "16px" {
		t.Fatalf("unexpected AdminTheme: %+v", cfg.AdminTheme)
	}
	if !cfg.AdminApp.AppMode || cfg.AdminApp.DefaultRoute != "/calendar" {
		t.Fatalf("unexpected AdminApp: %+v", cfg.AdminApp)
	}
	if len(cfg.AdminApp.SidebarConfig.Groups) != 1 || cfg.AdminApp.SidebarConfig.Groups[0].Items[0].BadgeKey != "pending_visits" {
		t.Fatalf("unexpected SidebarConfig: %+v", cfg.AdminApp.SidebarConfig)
	}
}

func TestValidateAdminThemeRejectsInvalidInputs(t *testing.T) {
	cases := []struct {
		name  string
		theme AdminTheme
		want  string
	}{
		{name: "bad preset", theme: AdminTheme{Preset: "neon-dark"}, want: "unsupported admin_theme.preset"},
		{name: "bad sidebar hex", theme: AdminTheme{SidebarBG: "red"}, want: "sidebar_bg"},
		{name: "bad page hex", theme: AdminTheme{PageBG: "#123"}, want: "page_bg"},
		{name: "bad card hex", theme: AdminTheme{CardBG: "#gggggg"}, want: "card_bg"},
		{name: "bad radius", theme: AdminTheme{Radius: "16px; color:red"}, want: "radius"},
		{name: "bad font css injection", theme: AdminTheme{FontFamily: "Inter; } body { display:none"}, want: "font_family"},
		{name: "bad font css func", theme: AdminTheme{FontFamily: "url(https://evil.example/font)"}, want: "font_family"},
		{name: "custom css traversal", theme: AdminTheme{CustomCSS: "../secret.css"}, want: "custom_css"},
		{name: "custom css non css", theme: AdminTheme{CustomCSS: "theme/override.js"}, want: ".css"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAdminTheme(tc.theme)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateAdminTheme(%+v) = %v, want substring %q", tc.theme, err, tc.want)
			}
		})
	}
}

func TestValidateAdminAppRejectsUnsafeRoutes(t *testing.T) {
	cases := []struct {
		name string
		app  AdminApp
		want string
	}{
		{
			name: "default route scheme",
			app:  AdminApp{DefaultRoute: "javascript:alert(1)"},
			want: "default_route",
		},
		{
			name: "default route no leading slash",
			app:  AdminApp{DefaultRoute: "calendar"},
			want: "start with '/'",
		},
		{
			name: "item path traversal",
			app: AdminApp{
				SidebarConfig: AdminSidebarConfig{
					Groups: []AdminSidebarGroup{{
						Label: "Ops",
						Items: []AdminSidebarItem{{Label: "Bad", Path: "/ops/../secret"}},
					}},
				},
			},
			want: "..",
		},
		{
			name: "role override bad url",
			app: AdminApp{
				Roles: map[string]AdminAppRole{
					"staff": {DefaultRoute: "https://evil.example"},
				},
			},
			want: "roles.staff.default_route",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAdminApp(tc.app)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateAdminApp(%+v) = %v, want substring %q", tc.app, err, tc.want)
			}
		})
	}
}

func TestValidateAdminAppWorkspaces(t *testing.T) {
	valid := AdminApp{
		Workspaces: []AdminWorkspace{
			{ID: "cms", Label: "Website CMS", AppMode: false, DefaultRoute: "/dashboard"},
			{ID: "erp", Label: "Operations ERP", AppMode: true, DefaultRoute: "/content/invoices"},
		},
	}
	if err := validateAdminApp(valid); err != nil {
		t.Fatalf("valid workspaces rejected: %v", err)
	}

	invalid := []struct {
		name string
		ws   []AdminWorkspace
		want string
	}{
		{
			name: "duplicate id",
			ws:   []AdminWorkspace{{ID: "cms", Label: "CMS"}, {ID: "CMS", Label: "CMS 2"}},
			want: "duplicated",
		},
		{
			name: "unsafe default route",
			ws:   []AdminWorkspace{{ID: "erp", Label: "ERP", DefaultRoute: "javascript:alert(1)"}},
			want: "default_route",
		},
		{
			name: "empty label",
			ws:   []AdminWorkspace{{ID: "crm", Label: " "}},
			want: "label",
		},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAdminApp(AdminApp{Workspaces: tc.ws})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateAdminApp = %v, want substring %q", err, tc.want)
			}
		})
	}
}
