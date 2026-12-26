package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/outbox"
	"github.com/hydrohq/hydrogo/internal/testdb"
)

func TestDeadLetterRejectsStaleLeaseBeforeInserting(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "outbox-dl.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	store := Store{Dialect: database.SQLite}
	event := outbox.Event{ID: "ev-1", Topic: "order.paid", AggregateID: "ord-1", PayloadVersion: 1, Attempts: 3}
	now := time.Now().UTC()
	if err := store.Enqueue(ctx, db, event.ID, event.Topic, event.AggregateID, event.PayloadVersion); err != nil {
		t.Fatal(err)
	}
	_, _, claimed, err := store.Claim(ctx, db, "worker-a", now.Add(time.Second), time.Minute)
	if err != nil || !claimed {
		t.Fatalf("Claim failed: claimed=%v err=%v", claimed, err)
	}

	if err := store.DeadLetter(ctx, db, event, "worker-stale", "wrong-token", "boom"); !errors.Is(err, outbox.ErrLeaseInvalid) {
		t.Fatalf("expected ErrLeaseInvalid, got %v", err)
	}
	var dlCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox_dead_letters`).Scan(&dlCount); err != nil {
		t.Fatal(err)
	}
	if dlCount != 0 {
		t.Fatalf("stale DeadLetter must not insert poison row into outbox_dead_letters, got %d", dlCount)
	}
}
