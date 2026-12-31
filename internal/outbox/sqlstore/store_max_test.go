package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/outbox"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func openScopedOutboxDB(t *testing.T) database.DB {
	t.Helper()
	db, err := database.Open(context.Background(), database.SQLite, filepath.Join(t.TempDir(), "outbox.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE outbox_events (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL DEFAULT '', topic TEXT NOT NULL, aggregate_id TEXT NOT NULL, payload_version INTEGER NOT NULL, available_at TEXT NOT NULL DEFAULT '1970-01-01T00:00:00Z', attempts INTEGER NOT NULL DEFAULT 0, lease_owner TEXT, lease_token TEXT, lease_until TEXT, last_error TEXT)`,
		`CREATE TABLE outbox_dead_letters (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL DEFAULT '', topic TEXT NOT NULL, aggregate_id TEXT NOT NULL, payload_version INTEGER NOT NULL, attempts INTEGER NOT NULL, last_error TEXT NOT NULL, failed_at TEXT NOT NULL)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestScopedRetryDeadLetterAndIsolation(t *testing.T) {
	db := openScopedOutboxDB(t)
	store := Store{Dialect: database.SQLite, RequireTenantScope: true}
	unscoped := context.Background()
	scopeA, _ := tenant.NewScope("tenant-a", "alpha")
	scopeB, _ := tenant.NewScope("tenant-b", "beta")
	ctxA := tenant.WithScope(unscoped, scopeA)
	ctxB := tenant.WithScope(unscoped, scopeB)

	// Missing tenant scope fails closed on every RequireTenantScope method.
	if err := store.Enqueue(unscoped, db, "e0", "order.created", "o0", 1); err == nil {
		t.Fatal("expected tenant scope error on Enqueue")
	}
	if _, _, _, err := store.Claim(unscoped, db, "w", time.Now(), time.Minute); err == nil {
		t.Fatal("expected tenant scope error on Claim")
	}
	if err := store.Ack(unscoped, db, "e0", "w", "t"); err == nil {
		t.Fatal("expected tenant scope error on Ack")
	}
	if err := store.Retry(unscoped, db, "e0", "w", "t", time.Now(), "err"); err == nil {
		t.Fatal("expected tenant scope error on Retry")
	}
	if err := store.DeadLetter(unscoped, db, outbox.Event{ID: "e0"}, "w", "t", "err"); err == nil {
		t.Fatal("expected tenant scope error on DeadLetter")
	}

	// Enqueue in tenant A and verify tenant B cannot claim it.
	if err := store.Enqueue(ctxA, db, "evt-a", "order.created", "ord-a", 1); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, _, ok, err := store.Claim(ctxB, db, "w-b", now, time.Minute); err != nil || ok {
		t.Fatalf("tenant B claimed tenant A event: ok=%v err=%v", ok, err)
	}

	ev, tok, ok, err := store.Claim(ctxA, db, "w-a", now, time.Minute)
	if err != nil || !ok || ev.TenantID != "tenant-a" {
		t.Fatalf("claim tenant A: ev=%+v ok=%v err=%v", ev, ok, err)
	}
	// Wrong token on RetryScoped and DeadLetterScoped fails with ErrLeaseInvalid.
	if err := store.RetryScoped(ctxA, db, ev.ID, "w-a", "bad-token", now, "boom"); !errors.Is(err, outbox.ErrLeaseInvalid) {
		t.Fatalf("RetryScoped bad token err = %v", err)
	}
	if err := store.DeadLetterScoped(ctxA, db, ev, "w-a", "bad-token", "boom"); !errors.Is(err, outbox.ErrLeaseInvalid) {
		t.Fatalf("DeadLetterScoped bad token err = %v", err)
	}
	// RetryScoped releases lease and updates availability.
	if err := store.RetryScoped(ctxA, db, ev.ID, "w-a", tok, now.Add(-time.Second), "transient"); err != nil {
		t.Fatalf("RetryScoped: %v", err)
	}
	// Re-claim and DeadLetterScoped succeeds.
	ev2, tok2, ok, err := store.Claim(ctxA, db, "w-a", now, time.Minute)
	if err != nil || !ok || ev2.LastError != "transient" || ev2.Attempts != 2 {
		t.Fatalf("reclaim after retry: ev=%+v ok=%v err=%v", ev2, ok, err)
	}
	if err := store.DeadLetterScoped(ctxA, db, ev2, "w-a", tok2, "poison"); err != nil {
		t.Fatalf("DeadLetterScoped: %v", err)
	}
	var dlCount int
	if err := db.QueryRowContext(ctxA, `SELECT COUNT(*) FROM outbox_dead_letters WHERE id = 'evt-a' AND tenant_id = 'tenant-a'`).Scan(&dlCount); err != nil || dlCount != 1 {
		t.Fatalf("expected 1 dead letter row, got %d err=%v", dlCount, err)
	}
	if err := store.AckScoped(ctxA, db, ev2.ID, "w-a", tok2); !errors.Is(err, outbox.ErrLeaseInvalid) {
		t.Fatalf("expected ErrLeaseInvalid on already dead-lettered event, got %v", err)
	}

	// Utility helper checks.
	if _, err := parseOutboxTime(123); err == nil {
		t.Fatal("expected unsupported timestamp type error")
	}
	if got, err := parseOutboxTime([]byte("2026-12-31T10:00:00Z")); err != nil || got.Year() != 2026 {
		t.Fatalf("parseOutboxTime bytes: %v %v", got, err)
	}
	if got, err := parseOutboxTime(now); err != nil || !got.Equal(now) {
		t.Fatalf("parseOutboxTime time.Time: %v %v", got, err)
	}
	if (Store{Dialect: database.Postgres}).placeholder(3) != "$3" {
		t.Fatal("postgres placeholder mismatch")
	}
	if _, ok := (Store{Dialect: database.MySQL}).dbTimeValue(now).(time.Time); !ok {
		t.Fatal("mysql dbTimeValue should return time.Time")
	}
}
