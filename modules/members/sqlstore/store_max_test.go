package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/members"
)

func TestMemberStoreCRUDAndGuardsMax(t *testing.T) {
	ctx := context.Background()
	if err := (Store{}).within(ctx, func(database.Executor) error { return nil }); err == nil {
		t.Fatal("expected nil DB error")
	}
	if got := (Store{Dialect: database.Postgres}).ph(3); got != "$3" {
		t.Fatalf("pg placeholder = %q", got)
	}
	if _, _, err := (Store{RequireTenantScope: true}).tenantClause(ctx, 1); err == nil {
		t.Fatal("expected missing tenant error")
	}

	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "members_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	scope, err := tenant.NewScope("mem-t1", "mem-t1")
	if err != nil {
		t.Fatal(err)
	}
	sctx := tenant.WithScope(ctx, scope)
	store := Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	now := time.Now().UTC()

	m := &members.Member{
		ID:           "m-max-1",
		Email:        "max@example.com",
		PasswordHash: "hash-1",
		Active:       true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := store.Create(sctx, m); err != nil {
		t.Fatalf("Create member: %v", err)
	}
	got, err := store.GetByEmail(sctx, "max@example.com")
	if err != nil || got.ID != m.ID {
		t.Fatalf("GetByEmail: %+v err=%v", got, err)
	}
	if err := store.UpdateEmail(sctx, m.ID, "max2@example.com"); err != nil {
		t.Fatalf("UpdateEmail: %v", err)
	}
	if err := store.UpdatePasswordHash(sctx, m.ID, "hash-2"); err != nil {
		t.Fatalf("UpdatePasswordHash: %v", err)
	}
	stats, err := store.Stats(sctx)
	if err != nil || stats.TotalMembers < 1 {
		t.Fatalf("Stats: %+v err=%v", stats, err)
	}
	if err := store.Delete(sctx, m.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}
