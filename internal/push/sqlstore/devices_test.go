package sqlstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/push"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestDeviceRepositoryUpsertIsolationAndDisable(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "push-devices.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	store := Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	t1Ctx := tenant.WithScope(ctx, tenant.Scope{TenantID: "ten_one", Slug: "one"})
	t2Ctx := tenant.WithScope(ctx, tenant.Scope{TenantID: "ten_two", Slug: "two"})

	saved, err := store.UpsertDevice(t1Ctx, push.Device{
		ID:            "pdev_1",
		PrincipalType: push.PrincipalStaff,
		PrincipalID:   "usr_1",
		Platform:      push.DevicePlatformAPNs,
		Token:         "apns-token-000111222333444555",
		DeviceName:    "iPhone 16",
	})
	if err != nil || saved.TenantID != "ten_one" {
		t.Fatalf("UpsertDevice failed: saved=%+v err=%v", saved, err)
	}

	// Cross-tenant read returns nothing.
	otherList, err := store.ListDevices(t2Ctx, push.PrincipalStaff, "usr_1")
	if err != nil || len(otherList) != 0 {
		t.Fatalf("expected tenant isolation, got %+v err=%v", otherList, err)
	}

	// Re-registering same platform+token replaces cleanly without duplicate constraint error.
	updated, err := store.UpsertDevice(t1Ctx, push.Device{
		ID:            "pdev_2",
		PrincipalType: push.PrincipalStaff,
		PrincipalID:   "usr_1",
		Platform:      push.DevicePlatformAPNs,
		Token:         "apns-token-000111222333444555",
		DeviceName:    "iPhone 16 Pro",
	})
	if err != nil {
		t.Fatalf("re-upsert failed: %v", err)
	}
	list, err := store.ListDevices(t1Ctx, push.PrincipalStaff, "usr_1")
	if err != nil || len(list) != 1 || list[0].ID != updated.ID || list[0].DeviceName != "iPhone 16 Pro" {
		t.Fatalf("unexpected list after upsert: %+v err=%v", list, err)
	}

	// Disable hides the device from ListDevices.
	if err := store.DisableDevice(t1Ctx, updated.ID); err != nil {
		t.Fatalf("DisableDevice: %v", err)
	}
	afterDisable, err := store.ListDevices(t1Ctx, push.PrincipalStaff, "usr_1")
	if err != nil || len(afterDisable) != 0 {
		t.Fatalf("expected 0 devices after disable, got %+v err=%v", afterDisable, err)
	}
}
