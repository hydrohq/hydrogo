package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/jobs"
	"github.com/hydrohq/hydrogo/internal/testdb"
)

func TestJobsFormatTimeFixedWidthMonotonic(t *testing.T) {
	t1 := time.Date(2026, 12, 27, 1, 2, 3, 0, time.UTC)
	t2 := time.Date(2026, 12, 27, 1, 2, 3, 900_000_000, time.UTC)
	s1 := formatTime(t1)
	s2 := formatTime(t2)
	if len(s1) != len(s2) {
		t.Fatalf("expected fixed-width timestamps, got %q (%d) and %q (%d)", s1, len(s1), s2, len(s2))
	}
	if !(s1 < s2) {
		t.Fatalf("expected %q < %q", s1, s2)
	}
}

func TestJobsExcludesExtCronRows(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "jobs-extcron.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	store := Store{Dialect: database.SQLite}
	now := time.Now().UTC()
	if err := store.Enqueue(ctx, db, jobs.Job{ID: "cron-1", Type: "ext_cron", Payload: "{}", AvailableAt: now.Add(-time.Minute), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.Enqueue(ctx, db, jobs.Job{ID: "cron-dead", Type: "ext_cron", Payload: "{}", AvailableAt: now, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE jobs SET dead_lettered = 1 WHERE id = 'cron-dead'`); err != nil {
		t.Fatal(err)
	}

	if _, _, claimed, err := store.Claim(ctx, db, "w1", now, time.Minute); err != nil || claimed {
		t.Fatalf("ext_cron must never be claimed: claimed=%v err=%v", claimed, err)
	}
	if list, err := store.List(ctx, db, 10); err != nil || len(list) != 0 {
		t.Fatalf("ext_cron must be excluded from List: len=%d err=%v", len(list), err)
	}
	if dl, err := store.ListDeadLetters(ctx, db, 10); err != nil || len(dl) != 0 {
		t.Fatalf("ext_cron must be excluded from ListDeadLetters: len=%d err=%v", len(dl), err)
	}
}
