package transport

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/modules/site"
)

// TestPinnedSettingsDrivePublicEndpoints covers the effective read path: a value
// pinned in config.yaml or HYDRO_SITE_SETTINGS must be what the public site
// receives, whether or not a stale row exists.
func TestPinnedSettingsDrivePublicEndpoints(t *testing.T) {
	_, handler, _ := openSiteDB(t)
	ctx := context.Background()
	for _, setting := range []site.Setting{
		{Key: "site.name", Value: "DB Name", Public: true, UpdatedAt: time.Now().UTC()},
		{Key: "site.title", Value: "DB Title", Public: true, UpdatedAt: time.Now().UTC()},
		{Key: site.ThemeSettingIDKey, Value: "default", Public: true, UpdatedAt: time.Now().UTC()},
		{Key: site.MaintenanceSettingKey, Value: `{"enabled":false}`, UpdatedAt: time.Now().UTC()},
	} {
		if err := handler.Service.SaveSetting(ctx, setting); err != nil {
			t.Fatal(err)
		}
	}
	handler.ConfigPinnedSettings = map[string]PinnedSetting{
		"site.name":                {Value: "Pinned Name", Source: "config.yaml"},
		"site.description":         {Value: "Pinned Description", Source: "env"},
		site.ThemeSettingIDKey:     {Value: "editorial", Source: "env"},
		site.MaintenanceSettingKey: {Value: `{"enabled":true,"headline":"Down for upgrades"}`, Source: "config.yaml"},
	}
	mux := adminMux(t, handler, siteAdmin)

	var settings map[string]string
	decodeData(t, call(t, mux, http.MethodGet, "/api/v1/site/settings", ""), &settings)
	if settings["site.name"] != "Pinned Name" {
		t.Fatalf("public site.name = %q, want the pinned value", settings["site.name"])
	}
	if settings["site.description"] != "Pinned Description" {
		t.Fatalf("a pinned setting with no stored row is missing: %v", settings)
	}
	if settings["site.title"] != "DB Title" {
		t.Fatalf("an unpinned setting should keep the stored value: %v", settings)
	}

	var themes struct {
		Active struct {
			ID string `json:"id"`
		} `json:"active"`
	}
	decodeData(t, call(t, mux, http.MethodGet, "/api/v1/site/themes", ""), &themes)
	if themes.Active.ID != "editorial" {
		t.Fatalf("public theme = %q, want the pinned one", themes.Active.ID)
	}

	var maintenance struct {
		Enabled  bool   `json:"enabled"`
		Active   bool   `json:"active"`
		Headline string `json:"headline"`
	}
	decodeData(t, call(t, mux, http.MethodGet, "/api/v1/site/maintenance", ""), &maintenance)
	if !maintenance.Enabled || !maintenance.Active || maintenance.Headline != "Down for upgrades" {
		t.Fatalf("public maintenance = %+v, want the pinned state", maintenance)
	}

	// The admin view reads the same pinned maintenance state.
	decodeData(t, call(t, mux, http.MethodGet, "/api/v1/admin/site/maintenance", ""), &maintenance)
	if !maintenance.Enabled || maintenance.Headline != "Down for upgrades" {
		t.Fatalf("admin maintenance = %+v, want the pinned state", maintenance)
	}
}

// TestStructuredSettingSavesRejectPins covers the structured endpoints: a
// pinned structured setting must fail closed instead of letting the process and
// the database diverge.
func TestStructuredSettingSavesRejectPins(t *testing.T) {
	handlerPins := func(pinKey string) Handler {
		_, handler, _ := openSiteDB(t)
		handler.ConfigPinnedSettings = map[string]PinnedSetting{pinKey: {Value: "{}", Source: "config.yaml"}}
		return handler
	}
	for _, tc := range []struct {
		name string
		key  string
		path string
		body string
	}{
		{name: "maintenance", key: site.MaintenanceSettingKey, path: "/api/v1/admin/site/maintenance", body: `{"enabled":false}`},
		{name: "staff notice", key: site.StaffNoticeSettingKey, path: "/api/v1/admin/site/staff-notice", body: `{"active":false,"message":"","severity":"info"}`},
		{name: "social links", key: "site.social_profiles", path: "/api/v1/admin/site/social-links", body: `{"profiles":[]}`},
		{name: "business profile", key: site.BusinessProfileSettingKey, path: "/api/v1/admin/site/business-profile", body: `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := handlerPins(tc.key)
			mux := adminMux(t, handler, siteAdmin)
			response := call(t, mux, http.MethodPut, tc.path, tc.body)
			if response.Code != http.StatusConflict {
				t.Fatalf("pinned %s PUT = %d, want 409 (%s)", tc.name, response.Code, response.Body.String())
			}
		})
	}

	// An unpinned structured save still works.
	_, handler, _ := openSiteDB(t)
	mux := adminMux(t, handler, siteAdmin)
	if response := call(t, mux, http.MethodPut, "/api/v1/admin/site/maintenance", `{"enabled":false}`); response.Code != http.StatusOK {
		t.Fatalf("unpinned maintenance PUT = %d (%s)", response.Code, response.Body.String())
	}
}

// TestAdminSettingsReportAndRejectPins covers the admin read and write path: a
// pinned key is reported as read-only with the tier that fixed it, a write that
// touches it is refused with a reason, and an unpinned key still saves.
func TestAdminSettingsReportAndRejectPins(t *testing.T) {
	_, handler, _ := openSiteDB(t)
	handler.ConfigPinnedSettings = map[string]PinnedSetting{
		"site.name": {Value: "Pinned Name", Source: "config.yaml"},
	}
	mux := adminMux(t, handler, siteAdmin)

	type settingRow struct {
		Key            string `json:"key"`
		Value          string `json:"value"`
		LockedByConfig bool   `json:"locked_by_config"`
		LockedBy       string `json:"locked_by"`
	}
	rows := func() map[string]settingRow {
		var list []settingRow
		decodeData(t, call(t, mux, http.MethodGet, "/api/v1/admin/site/settings", ""), &list)
		byKey := make(map[string]settingRow, len(list))
		for _, row := range list {
			byKey[row.Key] = row
		}
		return byKey
	}

	pinned := rows()["site.name"]
	if !pinned.LockedByConfig || pinned.LockedBy != "config.yaml" || pinned.Value != "Pinned Name" {
		t.Fatalf("pinned setting row = %+v, want the pinned value marked config.yaml", pinned)
	}
	if other := rows()["site.title"]; other.LockedByConfig || other.LockedBy != "" {
		t.Fatalf("unpinned setting row = %+v, want no lock flags", other)
	}

	conflict := call(t, mux, http.MethodPut, "/api/v1/admin/site/settings", `{"settings":[{"key":"site.name","value":"Renamed"}]}`)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("pinned PUT = %d, want 409 (%s)", conflict.Code, conflict.Body.String())
	}
	if !strings.Contains(conflict.Body.String(), "locked by config") {
		t.Fatalf("409 body does not explain the lock: %s", conflict.Body.String())
	}
	if got := rows()["site.name"].Value; got != "Pinned Name" {
		t.Fatalf("a refused write changed the effective value to %q", got)
	}

	if ok := call(t, mux, http.MethodPut, "/api/v1/admin/site/settings", `{"settings":[{"key":"site.title","value":"New Title"}]}`); ok.Code != http.StatusOK {
		t.Fatalf("unpinned PUT = %d (%s)", ok.Code, ok.Body.String())
	}
	if got := rows()["site.title"].Value; got != "New Title" {
		t.Fatalf("unpinned saved value = %q, want New Title", got)
	}
}
