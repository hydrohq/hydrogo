package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestTryClaimCronSlotAndPrune(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "cron-slot.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	store := Store{Dialect: database.SQLite}
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	won, err := store.TryClaimCronSlot(ctx, db, "ext-cron:sync:202612111200", "sync", "instance-a", now, 24*time.Hour)
	if err != nil || !won {
		t.Fatalf("first claim won=%v err=%v", won, err)
	}

	// Second instance for the same minute loses cleanly.
	wonAgain, err := store.TryClaimCronSlot(ctx, db, "ext-cron:sync:202612111200", "sync", "instance-b", now, 24*time.Hour)
	if err != nil || wonAgain {
		t.Fatalf("duplicate claim won=%v err=%v", wonAgain, err)
	}

	// Regular job workers must never claim future-held ext_cron slot rows.
	if _, _, claimed, err := store.Claim(ctx, db, "news-worker", now.Add(time.Minute), time.Minute); err != nil || claimed {
		t.Fatalf("Claim picked ext_cron row: claimed=%v err=%v", claimed, err)
	}

	// Pruning old slots deletes them cleanly and allows re-claiming if needed.
	if err := store.PruneCronSlots(ctx, db, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE type = 'ext_cron'`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("expected 0 remaining cron slots after prune, got %d", remaining)
	}
}
