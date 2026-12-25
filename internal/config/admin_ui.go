package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// AdminTheme configures the Admin SPA visual preset, CSS token overrides,
// light-only enforcement, and an optional custom stylesheet path.
type AdminTheme struct {
	Preset     string `yaml:"preset" json:"preset,omitempty"`
	SidebarBG  string `yaml:"sidebar_bg" json:"sidebar_bg,omitempty"`
	PageBG     string `yaml:"page_bg" json:"page_bg,omitempty"`
	CardBG     string `yaml:"card_bg" json:"card_bg,omitempty"`
	Radius     string `yaml:"radius" json:"radius,omitempty"`
	FontFamily string `yaml:"font_family" json:"font_family,omitempty"`
	ForceLight bool   `yaml:"force_light" json:"force_light,omitempty"`
	CustomCSS  string `yaml:"custom_css" json:"-"`
}

// IsZero reports whether any admin_theme customization is configured.
func (t AdminTheme) IsZero() bool {
	return strings.TrimSpace(t.Preset) == "" &&
		strings.TrimSpace(t.SidebarBG) == "" &&
		strings.TrimSpace(t.PageBG) == "" &&
		strings.TrimSpace(t.CardBG) == "" &&
		strings.TrimSpace(t.Radius) == "" &&
		strings.TrimSpace(t.FontFamily) == "" &&
		!t.ForceLight &&
		strings.TrimSpace(t.CustomCSS) == ""
}

// AdminApp configures app-mode navigation, default landing route, and
// role-scoped sidebar overrides without writing custom frontend code.
type AdminApp struct {
	AppMode         bool                    `yaml:"app_mode"`
	DefaultRoute    string                  `yaml:"default_route"`
	HideQuickCreate *bool                   `yaml:"hide_quick_create"`
	ShowSystem      *bool                   `yaml:"show_system"`
	SidebarConfig   AdminSidebarConfig      `yaml:"sidebar_config"`
	Roles           map[string]AdminAppRole `yaml:"roles"`
	Workspaces      []AdminWorkspace        `yaml:"workspaces"`
	Dashboards      []DashboardConfig       `yaml:"dashboards"`
}

// AdminWorkspace configures one switchable workspace (e.g. CMS, CRM, ERP) inside
// the same Admin Studio shell.
type AdminWorkspace struct {
	ID              string             `yaml:"id"`
	Label           string             `yaml:"label"`
	Labels          map[string]string  `yaml:"labels,omitempty" json:"labels,omitempty"`
	Icon            string             `yaml:"icon"`
	AppMode         bool               `yaml:"app_mode"`
	DefaultRoute    string             `yaml:"default_route"`
	HideQuickCreate *bool              `yaml:"hide_quick_create"`
	ShowSystem      *bool              `yaml:"show_system"`
	Permission      string             `yaml:"permission"`
	Roles           []string           `yaml:"roles"`
	SidebarConfig   AdminSidebarConfig `yaml:"sidebar_config"`
}

// AdminAppRole overrides AdminApp settings for a specific role name.
type AdminAppRole struct {
	AppMode         *bool               `yaml:"app_mode"`
	DefaultRoute    string              `yaml:"default_route"`
	HideQuickCreate *bool               `yaml:"hide_quick_create"`
	ShowSystem      *bool               `yaml:"show_system"`
	SidebarConfig   *AdminSidebarConfig `yaml:"sidebar_config"`
}

// AdminSidebarConfig defines custom sidebar groups and optional collection
// whitelisting when app_mode hides standard CMS navigation.
type AdminSidebarConfig struct {
	Groups          []AdminSidebarGroup `yaml:"groups"`
	ShowCollections []string            `yaml:"show_collections"`
}

// AdminSidebarGroup represents a labelled navigation group in the admin sidebar.
type AdminSidebarGroup struct {
	ID          string             `yaml:"id"`
	Label       string             `yaml:"label"`
	Labels      map[string]string  `yaml:"labels,omitempty" json:"labels,omitempty"`
	Collapsible bool               `yaml:"collapsible"`
	Items       []AdminSidebarItem `yaml:"items"`
}

// AdminSidebarItem defines a navigation entry inside an AdminSidebarGroup.
type AdminSidebarItem struct {
	ID         string            `yaml:"id"`
	Label      string            `yaml:"label"`
	Labels     map[string]string `yaml:"labels,omitempty" json:"labels,omitempty"`
	Path       string            `yaml:"path"`
	Icon       string            `yaml:"icon"`
	BadgeKey   string            `yaml:"badge_key"`
	Permission string            `yaml:"permission"`
	Roles      []string          `yaml:"roles"`
}

var (
	adminHexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	adminRadiusRe   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(px|rem|em)$`)
)

func validateAdminTheme(t AdminTheme) error {
	preset := strings.ToLower(strings.TrimSpace(t.Preset))
	switch preset {
	case "", "default", "soft-app", "minimal-rail":
	default:
		return fmt.Errorf("unsupported admin_theme.preset %q (expected default, soft-app, or minimal-rail)", t.Preset)
	}

	for _, c := range []struct {
		field string
		val   string
	}{
		{"admin_theme.sidebar_bg", t.SidebarBG},
		{"admin_theme.page_bg", t.PageBG},
		{"admin_theme.card_bg", t.CardBG},
	} {
		trimmed := strings.TrimSpace(c.val)
		if trimmed != "" && !adminHexColorRe.MatchString(trimmed) {
			return fmt.Errorf("%s must be a #rrggbb hex color", c.field)
		}
	}

	if r := strings.TrimSpace(t.Radius); r != "" {
		if len(r) > 16 || !adminRadiusRe.MatchString(r) {
			return fmt.Errorf("admin_theme.radius %q must be a numeric px, rem, or em length", t.Radius)
		}
	}

	if ff := strings.TrimSpace(t.FontFamily); ff != "" {
		if len(ff) > 200 || strings.ContainsAny(ff, ";{}<>\"\r\n\x00") {
			return errors.New("admin_theme.font_family contains invalid characters or exceeds 200 characters")
		}
		lower := strings.ToLower(ff)
		if strings.Contains(lower, "url(") || strings.Contains(lower, "expression(") {
			return errors.New("admin_theme.font_family must not contain css functions")
		}
	}

	if css := strings.TrimSpace(t.CustomCSS); css != "" {
		if len(css) > 512 || strings.ContainsAny(css, "\x00\r\n") {
			return errors.New("admin_theme.custom_css path is invalid")
		}
		if hasPathTraversalSegment(css) {
			return errors.New("admin_theme.custom_css must not contain '..' path segments")
		}
		if strings.ToLower(filepath.Ext(css)) != ".css" {
			return errors.New("admin_theme.custom_css must point to a .css file")
		}
	}

	return nil
}

func validateAdminApp(a AdminApp) error {
	if strings.TrimSpace(a.DefaultRoute) != "" {
		if err := validateAdminRoutePath("admin_app.default_route", a.DefaultRoute); err != nil {
			return err
		}
	}
	if err := validateAdminSidebarConfig("admin_app.sidebar_config", a.SidebarConfig); err != nil {
		return err
	}
	if len(a.Roles) > 64 {
		return errors.New("admin_app.roles allows at most 64 role overrides")
	}
	for roleName, roleCfg := range a.Roles {
		if strings.TrimSpace(roleName) == "" || strings.ContainsAny(roleName, "\x00\r\n") {
			return errors.New("admin_app.roles keys must be non-empty valid role names")
		}
		if strings.TrimSpace(roleCfg.DefaultRoute) != "" {
			if err := validateAdminRoutePath("admin_app.roles."+roleName+".default_route", roleCfg.DefaultRoute); err != nil {
				return err
			}
		}
		if roleCfg.SidebarConfig != nil {
			if err := validateAdminSidebarConfig("admin_app.roles."+roleName+".sidebar_config", *roleCfg.SidebarConfig); err != nil {
				return err
			}
		}
	}
	if len(a.Workspaces) > 16 {
		return errors.New("admin_app.workspaces allows at most 16 workspaces")
	}
	seenWS := make(map[string]struct{}, len(a.Workspaces))
	for i, ws := range a.Workspaces {
		wsID := strings.TrimSpace(ws.ID)
		if wsID == "" || strings.ContainsAny(wsID, " \t\r\n/\\") {
			return fmt.Errorf("admin_app.workspaces[%d].id must be a non-empty slug without spaces or slashes", i)
		}
		key := strings.ToLower(wsID)
		if _, dup := seenWS[key]; dup {
			return fmt.Errorf("admin_app.workspaces[%d].id %q is duplicated", i, wsID)
		}
		seenWS[key] = struct{}{}
		if strings.TrimSpace(ws.Label) == "" {
			return fmt.Errorf("admin_app.workspaces[%d].label must not be empty", i)
		}
		if strings.TrimSpace(ws.DefaultRoute) != "" {
			if err := validateAdminRoutePath(fmt.Sprintf("admin_app.workspaces[%d].default_route", i), ws.DefaultRoute); err != nil {
				return err
			}
		}
		if err := validateAdminSidebarConfig(fmt.Sprintf("admin_app.workspaces[%d].sidebar_config", i), ws.SidebarConfig); err != nil {
			return err
		}
	}
	if err := ValidateDashboards(a.Dashboards); err != nil {
		return err
	}
	return nil
}

func validateAdminSidebarConfig(prefix string, cfg AdminSidebarConfig) error {
	if len(cfg.Groups) > 32 {
		return fmt.Errorf("%s.groups allows at most 32 groups", prefix)
	}
	if len(cfg.ShowCollections) > 64 {
		return fmt.Errorf("%s.show_collections allows at most 64 entries", prefix)
	}
	for _, col := range cfg.ShowCollections {
		if strings.TrimSpace(col) == "" || strings.ContainsAny(col, "\x00\r\n") {
			return fmt.Errorf("%s.show_collections contains an invalid collection id", prefix)
		}
	}
	for gi, g := range cfg.Groups {
		if strings.TrimSpace(g.Label) == "" || strings.ContainsAny(g.Label, "\x00\r\n") {
			return fmt.Errorf("%s.groups[%d].label is required", prefix, gi)
		}
		if len(g.Items) > 64 {
			return fmt.Errorf("%s.groups[%d].items allows at most 64 items", prefix, gi)
		}
		for ii, item := range g.Items {
			if strings.TrimSpace(item.Label) == "" || strings.ContainsAny(item.Label, "\x00\r\n") {
				return fmt.Errorf("%s.groups[%d].items[%d].label is required", prefix, gi, ii)
			}
			if err := validateAdminRoutePath(fmt.Sprintf("%s.groups[%d].items[%d].path", prefix, gi, ii), item.Path); err != nil {
				return err
			}
			if strings.ContainsAny(item.BadgeKey, "\x00\r\n") || strings.ContainsAny(item.Permission, "\x00\r\n") {
				return fmt.Errorf("%s.groups[%d].items[%d] contains invalid control characters", prefix, gi, ii)
			}
		}
	}
	return nil
}

func validateAdminRoutePath(field, raw string) error {
	p := strings.TrimSpace(raw)
	if p == "" {
		return fmt.Errorf("%s is required", field)
	}
	if len(p) > 256 || hasControlChars(p) {
		return fmt.Errorf("%s contains invalid characters", field)
	}
	if !strings.HasPrefix(p, "/") {
		return fmt.Errorf("%s must start with '/'", field)
	}
	lower := strings.ToLower(p)
	if strings.Contains(lower, "://") || strings.HasPrefix(lower, "//") || strings.Contains(lower, "javascript:") {
		return fmt.Errorf("%s must be a relative admin route path", field)
	}
	if hasPathTraversalSegment(p) {
		return fmt.Errorf("%s must not contain '..' segments", field)
	}
	return nil
}

func hasPathTraversalSegment(raw string) bool {
	normalized := strings.ReplaceAll(raw, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func hasControlChars(raw string) bool {
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
