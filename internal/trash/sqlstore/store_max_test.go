package sqlstore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/trash"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestTrashStoreHelpersAndMoveRestoreMax(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "trash_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	// Helpers across dialects and kinds.
	pg := Store{Dialect: database.Postgres}
	if pg.p(2) != "$2" {
		t.Fatalf("pg placeholder: %q", pg.p(2))
	}
	now := time.Now().UTC()
	if _, ok := pg.dbTimeValue(now).(time.Time); !ok {
		t.Fatal("expected time.Time for Postgres")
	}
	for _, k := range []trash.Kind{trash.Pages, trash.News, trash.Submissions, trash.Media} {
		if tbl, ok := tableFor(k); !ok || tbl == "" {
			t.Fatalf("tableFor(%q) failed", k)
		}
	}
	if _, ok := tableFor("unknown"); ok {
		t.Fatal("expected unknown kind to fail tableFor")
	}
	if safeLabel(trash.Submissions, "secret") != "Form submission" {
		t.Fatal("submissions label must be masked")
	}
	if safeLabel(trash.Pages, "  ") != "Untitled" {
		t.Fatal("blank label must default to Untitled")
	}
	if len(safeLabel(trash.Pages, strings.Repeat("a", 200))) != 160 {
		t.Fatal("long label must truncate to 160")
	}
	if parseTime(now).IsZero() || parseTime([]byte(now.Format(time.RFC3339Nano))).IsZero() || !parseTime(99).IsZero() {
		t.Fatal("unexpected parseTime results")
	}

	// Move & Restore via top-level methods.
	scope, err := tenant.NewScope("tr-t1", "tr-t1")
	if err != nil {
		t.Fatal(err)
	}
	sctx := tenant.WithScope(ctx, scope)
	s := Store{
		DB:                 db,
		Dialect:            database.SQLite,
		RequireTenantScope: true,
		Enabled:            map[trash.Kind]bool{trash.Pages: true, trash.News: true, trash.Submissions: true, trash.Media: true},
	}
	if _, err := (Store{}).List(sctx, 10); err == nil {
		t.Fatal("expected error for nil DB")
	}
	if _, err := s.List(ctx, 10); err == nil {
		t.Fatal("expected missing tenant error")
	}
	_, err = db.ExecContext(ctx, `INSERT INTO pages (id, tenant_id, slug, title, created_at, updated_at) VALUES ('p1', 'tr-t1', 'home', 'Home', ?, ?)`, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Move(sctx, trash.Pages, "p1", now); err != nil {
		t.Fatalf("Move: %v", err)
	}
	items, err := s.List(sctx, 0) // defaults to 50
	if err != nil || len(items) != 1 || !items[0].Trashed {
		t.Fatalf("List after Move: %+v err=%v", items, err)
	}
	if err := s.Restore(sctx, trash.Pages, "p1", now.Add(-time.Hour)); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	items2, err := s.List(sctx, 10)
	if err != nil || len(items2) != 1 || items2[0].Trashed {
		t.Fatalf("List after Restore: %+v err=%v", items2, err)
	}
}
