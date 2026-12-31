package sqlstore

import (
	"context"
	"database/sql"
	"net/netip"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	_ "modernc.org/sqlite"
)

func TestBanStoreMax(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE security_ip_bans (address TEXT PRIMARY KEY, expires_at TEXT, created_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}

	store := BanStore{Dialect: database.SQLite}
	ctx := context.Background()
	now := time.Now().UTC()

	if _, err := store.ListActive(ctx, db, now, 0); err == nil {
		t.Fatal("expected limit validation error")
	}
	if err := store.Put(ctx, nil, netip.MustParsePrefix("10.0.0.0/24"), time.Time{}); err == nil {
		t.Fatal("expected nil executor error")
	}

	perm := netip.MustParsePrefix("10.0.1.0/24")
	active := netip.MustParsePrefix("10.0.2.5/32")
	expired := netip.MustParsePrefix("10.0.3.0/24")
	if err := store.Put(ctx, db, perm, time.Time{}); err != nil {
		t.Fatalf("Put perm: %v", err)
	}
	if err := store.Put(ctx, db, active, now.Add(time.Hour)); err != nil {
		t.Fatalf("Put active: %v", err)
	}
	if err := store.Put(ctx, db, expired, now.Add(-time.Hour)); err != nil {
		t.Fatalf("Put expired: %v", err)
	}

	list, err := store.ListActive(ctx, db, now, 10)
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 active bans, got %d: %+v", len(list), list)
	}

	if err := store.Remove(ctx, db, perm); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	list2, err := store.ListActive(ctx, db, now, 10)
	if err != nil || len(list2) != 1 {
		t.Fatalf("expected 1 ban after remove, got %d err=%v", len(list2), err)
	}

	// Non-SQLite dbTimeValue returns time.Time.
	pgStore := BanStore{Dialect: database.Postgres}
	if _, ok := pgStore.dbTimeValue(now).(time.Time); !ok {
		t.Fatal("expected time.Time for Postgres dialect")
	}

	// Corrupt prefix and corrupt expiry return errors.
	_, _ = db.Exec(`INSERT INTO security_ip_bans(address,expires_at,created_at) VALUES('not-a-prefix', NULL, ?)`, now.Format(time.RFC3339Nano))
	if _, err := store.ListActive(ctx, db, now, 10); err == nil {
		t.Fatal("expected error for invalid prefix")
	}
	_, _ = db.Exec(`DELETE FROM security_ip_bans WHERE address='not-a-prefix'`)
	_, _ = db.Exec(`INSERT INTO security_ip_bans(address,expires_at,created_at) VALUES('192.0.2.0/24', 'bad-time', ?)`, now.Format(time.RFC3339Nano))
	if _, err := store.ListActive(ctx, db, now, 10); err == nil {
		t.Fatal("expected error for invalid expiry")
	}
}
