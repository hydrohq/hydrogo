package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/commerce"
	"github.com/hydrohq/hydrogo/modules/site"
	sitestore "github.com/hydrohq/hydrogo/modules/site/repository/sqlstore"
)

func pinTestStore(t *testing.T) (*serveApp, sitestore.Store) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "pins.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatalf("ApplyMigrations: %v", err)
	}
	store := sitestore.Store{Dialect: database.SQLite}
	return &serveApp{db: db, siteStore: store}, store
}

// TestPinnedMaintenanceReachesTheServerReadPath covers the blocker: the
// middleware that blocks requests must read the config.yaml pin, not the stale
// database row.
func TestPinnedMaintenanceReachesTheServerReadPath(t *testing.T) {
	ctx := context.Background()
	app, store := pinTestStore(t)
	if err := store.UpsertSetting(ctx, app.db, site.Setting{Key: site.MaintenanceSettingKey, Value: `{"enabled":false}`}); err != nil {
		t.Fatal(err)
	}
	pinned := `{"enabled":true,"headline":"Upgrades","allowlist":["10.0.0.1"]}`
	app.cfg = config.Config{SiteSettings: map[string]string{site.MaintenanceSettingKey: pinned}}
	pins := app.cfg.SiteSettingPins()

	setting, found, err := resolveSiteSetting(ctx, pins, app.siteStore, app.db, site.MaintenanceSettingKey)
	if err != nil || !found {
		t.Fatalf("resolve maintenance: found=%v err=%v", found, err)
	}
	maintenance := site.MaintenanceFromSetting(setting)
	if !maintenance.Enabled {
		t.Fatal("pinned maintenance must win over the disabled database row")
	}
	if len(maintenance.Allowlist) != 1 || maintenance.Allowlist[0] != "10.0.0.1" {
		t.Fatalf("allowlist = %v", maintenance.Allowlist)
	}

	app.cfg = config.Config{}
	setting, found, err = resolveSiteSetting(ctx, app.cfg.SiteSettingPins(), app.siteStore, app.db, site.MaintenanceSettingKey)
	if err != nil || !found || site.MaintenanceFromSetting(setting).Enabled {
		t.Fatal("without a pin the database value must still apply")
	}
}

// TestPinnedShippingReachesCheckoutPricing covers the high finding: the
// checkout pricing resolver must not overwrite a pinned shipping rate.
func TestPinnedShippingReachesCheckoutPricing(t *testing.T) {
	ctx := context.Background()
	app, store := pinTestStore(t)
	if err := store.UpsertSetting(ctx, app.db, site.Setting{Key: "commerce.shipping_flat_rate_cents", Value: "1600", Public: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSetting(ctx, app.db, site.Setting{Key: "commerce.shipping_free_above_cents", Value: "50000", Public: true}); err != nil {
		t.Fatal(err)
	}
	app.cfg = config.Config{SiteSettings: map[string]string{
		"commerce.shipping_flat_rate_cents":  "250",
		"commerce.shipping_free_above_cents": "9000",
	}}
	pricing := app.resolveCommercePricing(commerce.PricingConfig{})(ctx)
	if pricing.ShippingFlatRateCents != 250 || pricing.ShippingFreeAboveCents != 9000 {
		t.Fatalf("pinned pricing not applied: flat=%d freeAbove=%d", pricing.ShippingFlatRateCents, pricing.ShippingFreeAboveCents)
	}

	app.cfg = config.Config{}
	pricing = app.resolveCommercePricing(commerce.PricingConfig{})(ctx)
	if pricing.ShippingFlatRateCents != 1600 || pricing.ShippingFreeAboveCents != 50000 {
		t.Fatalf("database pricing lost without pins: flat=%d freeAbove=%d", pricing.ShippingFlatRateCents, pricing.ShippingFreeAboveCents)
	}
}

// TestPinnedSiteSettingsReachListReaders covers SEO/feed/studio reads that use
// the list helper instead of single-key lookups.
func TestPinnedSiteSettingsReachListReaders(t *testing.T) {
	ctx := context.Background()
	app, store := pinTestStore(t)
	for _, setting := range []site.Setting{
		{Key: "site.name", Value: "DB Name", Public: true},
		{Key: "appearance.favicon_url", Value: "/db.ico", Public: true},
	} {
		if err := store.UpsertSetting(ctx, app.db, setting); err != nil {
			t.Fatal(err)
		}
	}
	app.cfg = config.Config{SiteSettings: map[string]string{
		"site.name":              "Pinned Name",
		"site.description":       "Pinned Description",
		"appearance.favicon_url": "/pinned.ico",
	}}
	settings, err := resolveSiteSettings(ctx, app.cfg.SiteSettingPins(), app.siteStore, app.db)
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[string]string, len(settings))
	public := make(map[string]bool, len(settings))
	for _, setting := range settings {
		values[setting.Key] = setting.Value
		public[setting.Key] = setting.Public
	}
	if values["site.name"] != "Pinned Name" || values["appearance.favicon_url"] != "/pinned.ico" {
		t.Fatalf("existing rows not overlaid: %v", values)
	}
	if values["site.description"] != "Pinned Description" {
		t.Fatalf("pin-only setting missing from list: %v", values)
	}
	if public["site.description"] {
		t.Fatal("pin-only entries must stay private, matching the transport overlay")
	}
}

// TestPinnedStaffNoticeWins covers the admin support banner: the pinned notice
// must be what staff see, not the stale database row.
func TestPinnedStaffNoticeWins(t *testing.T) {
	ctx := context.Background()
	app, store := pinTestStore(t)
	expires := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	dbNotice := `{"active":true,"message":"Database notice","severity":"info","expires_at":"` + expires + `"}`
	pinnedNotice := `{"active":true,"message":"Pinned notice","severity":"warning","expires_at":"` + expires + `"}`
	if err := store.UpsertSetting(ctx, app.db, site.Setting{Key: site.StaffNoticeSettingKey, Value: dbNotice}); err != nil {
		t.Fatal(err)
	}
	app.cfg = config.Config{SiteSettings: map[string]string{site.StaffNoticeSettingKey: pinnedNotice}}

	setting, found, err := resolveSiteSetting(ctx, app.cfg.SiteSettingPins(), app.siteStore, app.db, site.StaffNoticeSettingKey)
	if err != nil || !found {
		t.Fatalf("resolve staff notice: found=%v err=%v", found, err)
	}
	notice := site.StaffBroadcastNoticeFromSetting(setting)
	if notice.Message != "Pinned notice" || notice.Severity != "warning" {
		t.Fatalf("staff notice = %+v, want the pinned value", notice)
	}
}

// TestInvalidMaintenancePinFallsBackToDatabase keeps a typo from silently
// disabling maintenance mode.
func TestInvalidMaintenancePinFallsBackToDatabase(t *testing.T) {
	ctx := context.Background()
	app, store := pinTestStore(t)
	if err := store.UpsertSetting(ctx, app.db, site.Setting{Key: site.MaintenanceSettingKey, Value: `{"enabled":true,"headline":"Upgrades"}`}); err != nil {
		t.Fatal(err)
	}
	app.cfg = config.Config{SiteSettings: map[string]string{
		site.MaintenanceSettingKey: `{"enabled":"true","starts_at":"2026-12-14 09:00"}`,
	}}
	maintenance, found, err := resolveMaintenanceSetting(ctx, app.cfg.SiteSettingPins(), app.siteStore, app.db, nil)
	if err != nil || !found {
		t.Fatalf("resolve maintenance: found=%v err=%v", found, err)
	}
	if !maintenance.Enabled || maintenance.Headline != "Upgrades" {
		t.Fatalf("invalid pin must fall back to the database row, got %+v", maintenance)
	}
}
