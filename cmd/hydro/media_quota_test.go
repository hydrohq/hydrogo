package main

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func openQuotaTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(context.Background(), database.SQLite, "file:media-quota-"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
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
