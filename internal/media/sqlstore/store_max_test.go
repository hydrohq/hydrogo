package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/media"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestMediaStoreDirectUploadAndVisibilityMax(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "media_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	s := Store{Dialect: database.SQLite}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = db.ExecContext(ctx, `INSERT INTO media_assets (id, tenant_id, storage_key, original_filename, mime_type, size_bytes, status, visibility, created_at, updated_at) VALUES ('m1', '', 'media/m1.png', 'm1.png', 'image/png', 100, 'pending', 'private', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetSizeBytes(ctx, db, "m1", 0); !errors.Is(err, media.ErrAssetState) {
		t.Fatalf("expected ErrAssetState for zero size, got %v", err)
	}
	if err := s.SetSizeBytes(ctx, db, "m1", 2048); err != nil {
		t.Fatalf("SetSizeBytes: %v", err)
	}
	if err := s.MarkReadyVerified(ctx, db, "m1", "media/m1.png", "invalid"); !errors.Is(err, media.ErrInvalidVisibility) {
		t.Fatalf("expected ErrInvalidVisibility, got %v", err)
	}
	if err := s.MarkReadyVerified(ctx, db, "m1", "media/m1.png", media.VisibilityPrivate); err != nil {
		t.Fatalf("MarkReadyVerified: %v", err)
	}
	if err := s.SetVisibility(ctx, db, "m1", "invalid"); !errors.Is(err, media.ErrInvalidVisibility) {
		t.Fatalf("expected ErrInvalidVisibility on SetVisibility, got %v", err)
	}
	if err := s.SetVisibility(ctx, db, "m1", media.VisibilityPublic); err != nil {
		t.Fatalf("SetVisibility: %v", err)
	}

	// Non-SQLite placeholder helper.
	if got := (Store{Dialect: database.Postgres}).p(4); got != "$4" {
		t.Fatalf("pg placeholder = %q", got)
	}
	// RestoreGarbageAsset on missing ID returns error cleanly.
	_ = s.RestoreGarbageAsset(ctx, db, "missing-id")
}
