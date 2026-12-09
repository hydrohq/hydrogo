package main

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/media"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func openQuotaTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(context.Background(), database.SQLite, "file:media-quota-"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS media_assets (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, size_bytes INTEGER NOT NULL, deleted_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS media_variants (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, size_bytes INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS hydro_collection_records (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, collection_id TEXT NOT NULL, data_json TEXT NOT NULL)`,
	} {
		if _, err := db.Exec(ddl); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestMediaQuotaCheckerRunsPlatformHookForTenantUploads(t *testing.T) {
	previous := mediaStorageQuotaHook
	t.Cleanup(func() { mediaStorageQuotaHook = previous })

	scope, err := tenant.NewScope("tenant-hook", "hook")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)

	var gotTenant string
	var gotIncoming int64
	mediaStorageQuotaHook = func(_ context.Context, _ *sql.DB, _, tenantID string, incoming int64) error {
		gotTenant = tenantID
		gotIncoming = incoming
		return nil
	}

	checker := mediaQuotaChecker{db: openQuotaTestDB(t), dialect: string(database.SQLite)}
	if err := checker.CheckStorageQuota(ctx, 4096); err != nil {
		t.Fatalf("check storage quota: %v", err)
	}
	if gotTenant != "tenant-hook" || gotIncoming != 4096 {
		t.Fatalf("hook arguments = %q/%d, want tenant-hook/4096", gotTenant, gotIncoming)
	}
}

func TestMediaQuotaCheckerPropagatesPlatformHookRejection(t *testing.T) {
	previous := mediaStorageQuotaHook
	t.Cleanup(func() { mediaStorageQuotaHook = previous })

	scope, err := tenant.NewScope("tenant-hook", "hook")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)

	want := errors.New("storage over limit")
	mediaStorageQuotaHook = func(context.Context, *sql.DB, string, string, int64) error {
		return want
	}

	checker := mediaQuotaChecker{db: openQuotaTestDB(t), dialect: string(database.SQLite)}
	if err := checker.CheckStorageQuota(ctx, 1); !errors.Is(err, want) {
		t.Fatalf("check storage quota = %v, want %v", err, want)
	}
}

func TestMediaQuotaCheckerSkipsPlatformHookWithoutTenantScope(t *testing.T) {
	previous := mediaStorageQuotaHook
	t.Cleanup(func() { mediaStorageQuotaHook = previous })

	called := false
	mediaStorageQuotaHook = func(context.Context, *sql.DB, string, string, int64) error {
		called = true
		return nil
	}

	checker := mediaQuotaChecker{db: openQuotaTestDB(t), dialect: string(database.SQLite)}
	if err := checker.CheckStorageQuota(context.Background(), 1); err != nil {
		t.Fatalf("check storage quota: %v", err)
	}
	if called {
		t.Fatal("platform hook ran without a tenant scope")
	}
}

func TestMediaQuotaCheckerReservesThroughPlatformHook(t *testing.T) {
	previous := mediaStorageReserveHook
	t.Cleanup(func() { mediaStorageReserveHook = previous })

	scope, err := tenant.NewScope("tenant-hook", "hook")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)
	db := openQuotaTestDB(t)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	var gotReservation media.QuotaReservation
	mediaStorageReserveHook = func(_ context.Context, _ database.QueryExecutor, _ *sql.DB, _, tenantID string, reservation media.QuotaReservation) error {
		if tenantID != "tenant-hook" {
			t.Fatalf("tenant = %q, want tenant-hook", tenantID)
		}
		gotReservation = reservation
		return nil
	}

	checker := mediaQuotaChecker{db: db, dialect: string(database.SQLite)}
	reservation := media.QuotaReservation{AssetID: "asset-1", CountedBytes: 10, IncomingBytes: 4096}
	if err := checker.ReserveStorage(ctx, tx, reservation); err != nil {
		t.Fatalf("reserve storage: %v", err)
	}
	if gotReservation != reservation {
		t.Fatalf("reservation = %+v, want %+v", gotReservation, reservation)
	}
}

func TestGenericReserveStorageAccountsForPendingBytes(t *testing.T) {
	previous := mediaStorageReserveHook
	t.Cleanup(func() { mediaStorageReserveHook = previous })
	mediaStorageReserveHook = nil

	scope, err := tenant.NewScope("tenant-cap", "cap")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)
	db := openQuotaTestDB(t)
	if _, err := db.Exec(`INSERT INTO media_assets (id, tenant_id, size_bytes) VALUES ('pending', 'tenant-cap', 900)`); err != nil {
		t.Fatal(err)
	}
	checker := mediaQuotaChecker{db: db, dialect: string(database.SQLite)}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	// Replacing the pending 900 bytes with 950 fits the default 5 GiB plan.
	if err := checker.ReserveStorage(ctx, tx, media.QuotaReservation{AssetID: "pending", CountedBytes: 900, IncomingBytes: 950}); err != nil {
		t.Fatalf("reserve within limit: %v", err)
	}
	if err := checker.ReserveStorage(ctx, tx, media.QuotaReservation{AssetID: "pending", CountedBytes: 900, IncomingBytes: tenant.DefaultMaxStorageBytes + 1}); err == nil {
		t.Fatal("reservation over the limit must fail")
	}
}
