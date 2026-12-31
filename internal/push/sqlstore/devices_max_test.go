package sqlstore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/push"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestPushDevicesAndHelpersMax(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "push_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	scope, err := tenant.NewScope("push-t1", "push-t1")
	if err != nil {
		t.Fatal(err)
	}
	scopedCtx := tenant.WithScope(ctx, scope)
	store := Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}

	dev, err := store.UpsertDevice(scopedCtx, push.Device{
		ID:            "dev-1",
		PrincipalType: push.PrincipalStaff,
		PrincipalID:   "u1",
		Platform:      push.DevicePlatformAPNs,
		Token:         "apns-token-1234567890",
		DeviceName:    "iPhone",
		Keys:          json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("UpsertDevice: %v", err)
	}
	if dev.TenantID != "push-t1" {
		t.Fatalf("expected tenant push-t1, got %q", dev.TenantID)
	}

	// Re-upserting same token replaces previous record.
	if _, err := store.UpsertDevice(scopedCtx, push.Device{
		ID:            "dev-2",
		PrincipalType: push.PrincipalStaff,
		PrincipalID:   "u1",
		Platform:      push.DevicePlatformAPNs,
		Token:         "apns-token-1234567890",
		DeviceName:    "iPhone Renamed",
	}); err != nil {
		t.Fatalf("UpsertDevice replace: %v", err)
	}

	list, err := store.ListDevices(scopedCtx, push.PrincipalStaff, "u1")
	if err != nil || len(list) != 1 || list[0].ID != "dev-2" {
		t.Fatalf("ListDevices: len=%d err=%v", len(list), err)
	}

	if err := store.DeleteDevice(scopedCtx, push.PrincipalStaff, "u1", "missing"); !errors.Is(err, push.ErrDeviceNotFound) {
		t.Fatalf("expected ErrDeviceNotFound, got %v", err)
	}
	if err := store.DeleteDevice(scopedCtx, push.PrincipalStaff, "u1", "dev-2"); err != nil {
		t.Fatalf("DeleteDevice: %v", err)
	}
	list2, err := store.ListDevices(scopedCtx, push.PrincipalStaff, "u1")
	if err != nil || len(list2) != 0 {
		t.Fatalf("expected empty list after DeleteDevice, got %d err=%v", len(list2), err)
	}

	// Postgres helper branches and time parsing.
	pg := Store{Dialect: database.Postgres}
	if pg.p(3) != "$3" {
		t.Fatalf("pg placeholder: %q", pg.p(3))
	}
	if _, ok := pg.dbNow().(time.Time); !ok {
		t.Fatal("expected time.Time from pg.dbNow")
	}
	now := time.Now().UTC()
	for _, raw := range []any{now, now.Format(time.RFC3339Nano), []byte(now.Format(time.RFC3339Nano))} {
		if _, err := parseDeviceTime(raw); err != nil {
			t.Fatalf("parseDeviceTime(%T): %v", raw, err)
		}
		if got := parsePushTime(raw); got.IsZero() {
			t.Fatalf("parsePushTime(%T) returned zero time", raw)
		}
	}
	if _, err := parseDeviceTime(42); err == nil {
		t.Fatal("expected error for invalid device time")
	}
	if got := parsePushTime(42); !got.IsZero() {
		t.Fatalf("expected zero time for invalid push time, got %v", got)
	}
}
