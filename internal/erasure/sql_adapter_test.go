package erasure

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestSQLAdapterRejectsTypedNilExecutor(t *testing.T) {
	var db *sql.DB
	err := (SQLAdapter{Dialect: database.SQLite}).Apply(context.Background(), db, Intent{EditionID: "site", TenantID: "tenant-a", TargetID: "asset", Kind: "erase.media"})
	if err == nil {
		t.Fatal("typed nil erasure executor was accepted")
	}
}

func TestSQLAdapterRejectsUnsupportedDialect(t *testing.T) {
	err := (SQLAdapter{Dialect: database.Dialect("oracle")}).Apply(context.Background(), nil, Intent{EditionID: "site", TenantID: "tenant-a", TargetID: "asset", Kind: "erase.media"})
	if err == nil || !strings.Contains(err.Error(), "unsupported database dialect") {
		t.Fatalf("unsupported dialect error = %v", err)
	}
}

func TestSQLiteSQLAdapterReplayIsIdempotentForPagesAndMedia(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "erasure.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO pages (id,title,version,locale,slug,body,status,revision,publication_generation,created_at,updated_at,tenant_id) VALUES ('erase-page','Title',1,'en','erase','body','draft',1,0,'2026-01-01','2026-01-01','tenant-a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO page_revisions (id,page_id,revision,locale,slug,title,body,created_at,tenant_id) VALUES ('erase-revision','erase-page',1,'en','erase','Title','body','2026-01-01','tenant-a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO media_assets (id,storage_key,original_filename,mime_type,size_bytes,width,height,visibility,status,created_at,updated_at,tenant_id) VALUES ('erase-media','erase/key','x.png','image/png',1,0,0,'private','ready','2026-01-01','2026-01-01','tenant-a')`); err != nil {
		t.Fatal(err)
	}
	log, err := New(filepath.Join(tempDirReal(t), "erasure.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, intent := range []Intent{{ID: "erase-page-op", EditionID: "site", TenantID: "tenant-a", TargetID: "erase-page", Kind: "erase.page"}, {ID: "erase-media-op", EditionID: "site", TenantID: "tenant-a", TargetID: "erase-media", Kind: "erase.media"}} {
		if _, err := log.Append(intent); err != nil {
			t.Fatal(err)
		}
	}
	adapter := SQLAdapter{Dialect: database.SQLite}
	checkpoint, err := log.Replay(ctx, 0, func(ctx context.Context, intent Intent) error {
		return database.NewTransactor(db).Within(ctx, func(tx database.Executor) error { return adapter.Apply(ctx, tx, intent) })
	})
	if err != nil || checkpoint.Sequence != 2 {
		t.Fatalf("first adapter replay = %#v/%v", checkpoint, err)
	}
	if _, err := log.Replay(ctx, 0, func(ctx context.Context, intent Intent) error {
		return database.NewTransactor(db).Within(ctx, func(tx database.Executor) error { return adapter.Apply(ctx, tx, intent) })
	}); err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	var pages, revisions, media int
	for table, target := range map[string]*int{"pages": &pages, "page_revisions": &revisions, "media_assets": &media} {
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if pages != 0 || revisions != 0 || media != 0 {
		t.Fatalf("erased rows = pages:%d revisions:%d media:%d", pages, revisions, media)
	}
	if err := adapter.Apply(ctx, db, Intent{EditionID: "site", TenantID: "tenant-a", TargetID: "x", Kind: "erase.unknown"}); err == nil || errors.Is(err, ErrInvalidIntent) {
		t.Fatalf("unsupported kind error = %v", err)
	}
}

func TestSQLAdapterRejectsCrossTenantDeleteAndMissingTenant(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "erasure-tenant.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO pages (id,title,version,locale,slug,body,status,revision,publication_generation,created_at,updated_at,tenant_id) VALUES ('victim-page','Title',1,'en','victim','body','draft',1,0,'2026-01-01','2026-01-01','tenant-b')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO page_revisions (id,page_id,revision,locale,slug,title,body,created_at,tenant_id) VALUES ('victim-revision','victim-page',1,'en','victim','Title','body','2026-01-01','tenant-b')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO media_assets (id,storage_key,original_filename,mime_type,size_bytes,width,height,visibility,status,created_at,updated_at,tenant_id) VALUES ('victim-media','erase/key','x.png','image/png',1,0,0,'private','ready','2026-01-01','2026-01-01','tenant-b')`); err != nil {
		t.Fatal(err)
	}
	adapter := SQLAdapter{Dialect: database.SQLite}
	if err := adapter.Apply(ctx, db, Intent{EditionID: "site", TargetID: "victim-page", Kind: "erase.page"}); !errors.Is(err, ErrInvalidIntent) {
		t.Fatalf("missing tenant error = %v, want ErrInvalidIntent", err)
	}
	for _, intent := range []Intent{
		{ID: "cross-page", EditionID: "site", TenantID: "tenant-a", TargetID: "victim-page", Kind: "erase.page"},
		{ID: "cross-media", EditionID: "site", TenantID: "tenant-a", TargetID: "victim-media", Kind: "erase.media"},
	} {
		if err := adapter.Apply(ctx, db, intent); err != nil {
			t.Fatalf("cross-tenant apply %s: %v", intent.Kind, err)
		}
	}
	var pages, revisions, media int
	for table, target := range map[string]*int{"pages": &pages, "page_revisions": &revisions, "media_assets": &media} {
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE tenant_id = 'tenant-b'").Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if pages != 1 || revisions != 1 || media != 1 {
		t.Fatalf("cross-tenant erase deleted data: pages=%d revisions=%d media=%d", pages, revisions, media)
	}
}

func TestSQLAdapterSupportsMySQLPlaceholders(t *testing.T) {
	adapter := SQLAdapter{Dialect: database.MySQL}
	if adapter.placeholder(1) != "?" || adapter.placeholder(2) != "?" {
		t.Fatal("MySQL adapter must use positional ? placeholders")
	}
	if got := (SQLAdapter{Dialect: database.Postgres}).placeholder(2); got != "$2" {
		t.Fatalf("postgres placeholder = %q", got)
	}
}
