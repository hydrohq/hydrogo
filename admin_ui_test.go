package hydrogo

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRegisterAdminExtensionValidationAndSnapshot(t *testing.T) {
	app := New()
	assets := fstest.MapFS{
		"views/schedule.js": &fstest.MapFile{Data: []byte("export function mount() {}")},
		"widgets/kpi.js":    &fstest.MapFile{Data: []byte("export function mount() {}")},
	}

	err := app.RegisterAdminExtension(AdminExtension{
		ID:     "erp-ops",
		Name:   "ERP Operations",
		Assets: assets,
		Routes: []AdminRoute{{
			Path:       "/schedule",
			Title:      "Schedule",
			Entry:      "./views/schedule.js",
			Permission: "admin.content.read",
			Roles:      []string{"admin"},
		}},
		NavItems: []AdminNavItem{{
			ID:       "nav-schedule",
			Group:    "Operations",
			Label:    "Schedule",
			Path:     "/schedule",
			Icon:     "calendar",
			BadgeKey: "pending_tasks",
			Order:    10,
		}},
		Widgets: []AdminWidget{{
			ID:    "kpi-bar",
			Slot:  "sidebar-bottom",
			Entry: "widgets/kpi.js",
			Order: 1,
		}},
	})
	if err != nil {
		t.Fatalf("RegisterAdminExtension failed: %v", err)
	}

	exts := app.AdminExtensions()
	if len(exts) != 1 || exts[0].ID != "erp-ops" || exts[0].Routes[0].Entry != "views/schedule.js" {
		t.Fatalf("unexpected extensions snapshot: %+v", exts)
	}
	// Mutating returned snapshot must not affect stored registry.
	exts[0].Routes[0].Path = "/mutated"
	if got := app.AdminExtensions()[0].Routes[0].Path; got != "/schedule" {
		t.Fatalf("snapshot mutation leaked: %q", got)
	}

	if dup := app.RegisterAdminExtension(AdminExtension{ID: "erp-ops"}); dup == nil || !strings.Contains(dup.Error(), "duplicate") {
		t.Fatalf("expected duplicate error, got %v", dup)
	}

	badCases := []struct {
		name string
		ext  AdminExtension
	}{
		{name: "bad id", ext: AdminExtension{ID: "../evil"}},
		{name: "missing assets", ext: AdminExtension{ID: "noassets", Routes: []AdminRoute{{Path: "/a", Entry: "a.js"}}}},
		{name: "traversal entry", ext: AdminExtension{ID: "badentry", Assets: assets, Routes: []AdminRoute{{Path: "/a", Entry: "../a.js"}}}},
		{name: "non-js entry", ext: AdminExtension{ID: "badext", Assets: assets, Routes: []AdminRoute{{Path: "/a", Entry: "a.css"}}}},
		{name: "bad route scheme", ext: AdminExtension{ID: "badroute", Assets: assets, Routes: []AdminRoute{{Path: "https://evil.example", Entry: "a.js"}}}},
		{name: "bad widget slot", ext: AdminExtension{ID: "badslot", Assets: assets, Widgets: []AdminWidget{{ID: "w1", Slot: "footer", Entry: "a.js"}}}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := app.RegisterAdminExtension(tc.ext); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestAdminSidebarProviderRegistration(t *testing.T) {
	app := New()
	if err := app.AdminSidebarProvider("ops", func(ctx context.Context, rt *Runtime, staff StaffPrincipal) (AdminSidebarData, error) {
		return AdminSidebarData{
			Badges: map[string]AdminBadge{"queue": {Count: 5, Tone: "warning"}},
		}, nil
	}); err != nil {
		t.Fatalf("AdminSidebarProvider failed: %v", err)
	}
	if err := app.AdminSidebarProvider("ops", func(context.Context, *Runtime, StaffPrincipal) (AdminSidebarData, error) {
		return AdminSidebarData{}, nil
	}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
	if err := app.AdminSidebarProvider("", nil); err == nil {
		t.Fatal("expected error for empty provider name/fn")
	}
	providers := app.AdminSidebarProviders()
	if len(providers) != 1 || providers[0].Name != "ops" {
		t.Fatalf("unexpected providers: %+v", providers)
	}
}
