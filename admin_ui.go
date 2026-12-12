package hydrogo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// AdminBadge represents a live counter or short status pill displayed next to
// a sidebar navigation item matched by badge_key.
type AdminBadge struct {
	Count int    `json:"count"`
	Text  string `json:"text,omitempty"`
	Tone  string `json:"tone,omitempty"` // neutral, info, warning, danger, success
}

// AdminQueueItem represents one actionable row inside a sidebar or header widget queue.
type AdminQueueItem struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Count     int    `json:"count,omitempty"`
	ValueText string `json:"value_text,omitempty"`
	Progress  *int   `json:"progress,omitempty"`
	Href      string `json:"href,omitempty"`
	Tone      string `json:"tone,omitempty"`
}

// AdminQueueGroup represents a titled queue/KPI card rendered in a shell slot.
type AdminQueueGroup struct {
	ID         string           `json:"id"`
	Title      string           `json:"title"`
	Slot       string           `json:"slot,omitempty"` // sidebar-bottom (default), header-right
	Items      []AdminQueueItem `json:"items"`
	Permission string           `json:"permission,omitempty"`
	Roles      []string         `json:"roles,omitempty"`
}

// AdminSidebarData is returned by registered AdminSidebarProvider callbacks.
type AdminSidebarData struct {
	Badges map[string]AdminBadge `json:"badges,omitempty"`
	Queues []AdminQueueGroup     `json:"queues,omitempty"`
}

// AdminSidebarProvider computes dynamic sidebar counters and queue widgets for
// the currently authenticated staff member.
type AdminSidebarProvider func(ctx context.Context, rt *Runtime, staff StaffPrincipal) (AdminSidebarData, error)

// NamedAdminSidebarProvider pairs a unique registration name with a provider callback.
type NamedAdminSidebarProvider struct {
	Name    string
	Provide AdminSidebarProvider
}

// AdminRoute declares a custom admin view served from the extension's Assets FS.
type AdminRoute struct {
	Path       string
	Title      string
	Entry      string
	Permission string
	Roles      []string
}

// AdminNavItem declares a sidebar navigation entry contributed by an AdminExtension.
type AdminNavItem struct {
	ID         string
	Group      string
	Label      string
	Path       string
	Icon       string
	BadgeKey   string
	Permission string
	Order      int
	Roles      []string
}

// AdminWidget declares a mountable ESM widget rendered in a shell slot.
type AdminWidget struct {
	ID         string
	Slot       string // sidebar-bottom or header-right
	Entry      string
	Permission string
	Order      int
	Roles      []string
}

// AdminExtension registers custom admin UI routes, sidebar items, widgets, and
// prebuilt ESM assets under /admin/ext/<ID>/ without modifying HydroGo core.
type AdminExtension struct {
	ID       string
	Name     string
	Assets   fs.FS
	Routes   []AdminRoute
	NavItems []AdminNavItem
	Widgets  []AdminWidget
}

var adminExtIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

// RegisterAdminExtension registers an external Admin UI extension on a.
func (a *App) RegisterAdminExtension(ext AdminExtension) error {
	if a == nil {
		return errors.New("app is required")
	}
	id := strings.TrimSpace(ext.ID)
	if !adminExtIDPattern.MatchString(id) {
		return fmt.Errorf("invalid admin extension id %q", ext.ID)
	}
	ext.ID = id
	ext.Name = strings.TrimSpace(ext.Name)
	if ext.Name == "" {
		ext.Name = id
	}

	routesCopy := make([]AdminRoute, 0, len(ext.Routes))
	for _, r := range ext.Routes {
		cleanedPath, err := cleanAdminExtPath(r.Path)
		if err != nil {
			return fmt.Errorf("admin extension %s route %q: %w", id, r.Path, err)
		}
		entry, err := cleanAdminExtEntry(r.Entry)
		if err != nil {
			return fmt.Errorf("admin extension %s route %q entry: %w", id, r.Path, err)
		}
		r.Path = cleanedPath
		r.Entry = entry
		r.Title = strings.TrimSpace(r.Title)
		r.Permission = strings.TrimSpace(r.Permission)
		r.Roles = append([]string(nil), r.Roles...)
		routesCopy = append(routesCopy, r)
	}

	navCopy := make([]AdminNavItem, 0, len(ext.NavItems))
	for _, n := range ext.NavItems {
		cleanedPath, err := cleanAdminExtPath(n.Path)
		if err != nil {
			return fmt.Errorf("admin extension %s nav item %q: %w", id, n.Label, err)
		}
		if strings.TrimSpace(n.Label) == "" {
			return fmt.Errorf("admin extension %s nav item label is required", id)
		}
		n.Path = cleanedPath
		n.ID = strings.TrimSpace(n.ID)
		n.Group = strings.TrimSpace(n.Group)
		n.Label = strings.TrimSpace(n.Label)
		n.Icon = strings.TrimSpace(n.Icon)
		n.BadgeKey = strings.TrimSpace(n.BadgeKey)
		n.Permission = strings.TrimSpace(n.Permission)
		n.Roles = append([]string(nil), n.Roles...)
		navCopy = append(navCopy, n)
	}

	widgetsCopy := make([]AdminWidget, 0, len(ext.Widgets))
	for _, w := range ext.Widgets {
		slot := strings.ToLower(strings.TrimSpace(w.Slot))
		if slot != "sidebar-bottom" && slot != "header-right" {
			return fmt.Errorf("admin extension %s widget %q: unsupported slot %q", id, w.ID, w.Slot)
		}
		entry, err := cleanAdminExtEntry(w.Entry)
		if err != nil {
			return fmt.Errorf("admin extension %s widget %q entry: %w", id, w.ID, err)
		}
		w.ID = strings.TrimSpace(w.ID)
		if w.ID == "" {
			return fmt.Errorf("admin extension %s widget id is required", id)
		}
		w.Slot = slot
		w.Entry = entry
		w.Permission = strings.TrimSpace(w.Permission)
		w.Roles = append([]string(nil), w.Roles...)
		widgetsCopy = append(widgetsCopy, w)
	}

	if (len(routesCopy) > 0 || len(widgetsCopy) > 0) && ext.Assets == nil {
		return fmt.Errorf("admin extension %s requires Assets fs.FS for routes or widgets", id)
	}

	ext.Routes = routesCopy
	ext.NavItems = navCopy
	ext.Widgets = widgetsCopy

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.adminExtIDs == nil {
		a.adminExtIDs = make(map[string]struct{})
	}
	if _, exists := a.adminExtIDs[id]; exists {
		return fmt.Errorf("duplicate admin extension id %q", id)
	}
	a.adminExtIDs[id] = struct{}{}
	a.adminExtensions = append(a.adminExtensions, ext)
	return nil
}

// AdminExtensions returns a defensive snapshot of all registered AdminExtensions.
func (a *App) AdminExtensions() []AdminExtension {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]AdminExtension, len(a.adminExtensions))
	for i, ext := range a.adminExtensions {
		cp := ext
		cp.Routes = append([]AdminRoute(nil), ext.Routes...)
		cp.NavItems = append([]AdminNavItem(nil), ext.NavItems...)
		cp.Widgets = append([]AdminWidget(nil), ext.Widgets...)
		out[i] = cp
	}
	return out
}

// AdminSidebarProvider registers a named callback that feeds dynamic sidebar
// counters and queue widgets to GET /api/v1/admin/sidebar-data.
func (a *App) AdminSidebarProvider(name string, fn AdminSidebarProvider) error {
	if a == nil {
		return errors.New("app is required")
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || fn == nil {
		return errors.New("sidebar provider name and function are required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sidebarProviderNames == nil {
		a.sidebarProviderNames = make(map[string]struct{})
	}
	if _, exists := a.sidebarProviderNames[trimmed]; exists {
		return fmt.Errorf("duplicate admin sidebar provider %q", trimmed)
	}
	a.sidebarProviderNames[trimmed] = struct{}{}
	a.sidebarProviders = append(a.sidebarProviders, NamedAdminSidebarProvider{
		Name:    trimmed,
		Provide: fn,
	})
	return nil
}

// AdminSidebarProviders returns a snapshot copy of registered sidebar data providers.
func (a *App) AdminSidebarProviders() []NamedAdminSidebarProvider {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]NamedAdminSidebarProvider(nil), a.sidebarProviders...)
}

func cleanAdminExtPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("path is required")
	}
	if strings.ContainsAny(p, "\x00\r\n") {
		return "", errors.New("path contains control characters")
	}
	lower := strings.ToLower(p)
	if strings.Contains(lower, "://") || strings.HasPrefix(lower, "//") || strings.Contains(lower, "javascript:") {
		return "", errors.New("path must be a relative route")
	}
	if !strings.HasPrefix(p, "/") {
		return "", errors.New("path must start with '/'")
	}
	for _, seg := range strings.Split(strings.ReplaceAll(p, "\\", "/"), "/") {
		if seg == ".." {
			return "", errors.New("path must not contain '..'")
		}
	}
	return p, nil
}

func cleanAdminExtEntry(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("entry file is required")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n\\") || strings.HasPrefix(trimmed, "/") {
		return "", errors.New("entry must be a relative path")
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "", errors.New("entry must not contain '..'")
		}
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", errors.New("entry must remain inside assets root")
	}
	ext := strings.ToLower(path.Ext(cleaned))
	if ext != ".js" && ext != ".mjs" {
		return "", errors.New("entry must be a .js or .mjs module")
	}
	return cleaned, nil
}
