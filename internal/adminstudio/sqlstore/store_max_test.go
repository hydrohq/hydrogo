package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestAdminStudioDialectAndDigestBranchesMax(t *testing.T) {
	pg := Store{Dialect: database.Postgres}
	if pg.boolean(true) != "TRUE" || pg.boolean(false) != "FALSE" {
		t.Fatal("unexpected postgres boolean strings")
	}
	sq := Store{Dialect: database.SQLite}
	if sq.boolean(true) != "1" || sq.boolean(false) != "0" {
		t.Fatal("unexpected sqlite boolean strings")
	}
	now := time.Now().UTC()
	if _, ok := pg.dbTimeValue(now).(time.Time); !ok {
		t.Fatal("expected time.Time for postgres dbTimeValue")
	}
	if pg.p(2) != "$2" {
		t.Fatalf("pg placeholder = %q", pg.p(2))
	}

	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "studio_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	// Default digest preference details for unknown user.
	enabled, tz, freq, err := sq.digestPreferenceDetailsFor(ctx, db, "missing-user")
	if err != nil || enabled || tz != "UTC" || freq != string(adminstudio.DigestMonthly) {
		t.Fatalf("unexpected defaults: enabled=%v tz=%q freq=%q err=%v", enabled, tz, freq, err)
	}
	// Invalid timezone and frequency rejected.
	if err := sq.setDigestPreferenceWithFrequency(ctx, db, "u1", "Bad/Zone", string(adminstudio.DigestWeekly), true); err == nil {
		t.Fatal("expected invalid timezone error")
	}
	if err := sq.setDigestPreferenceWithFrequency(ctx, db, "u1", "UTC", "daily", true); err == nil {
		t.Fatal("expected invalid frequency error")
	}
	// Valid save + claim week idempotency.
	if err := sq.SetDigestPreference(ctx, db, "u1", "UTC", true); err != nil {
		t.Fatalf("SetDigestPreference: %v", err)
	}
	claimed, err := sq.ClaimDigestWeek(ctx, db, "u1", "2026-W01") // invalid length -> ErrInvalid
	if err == nil || claimed {
		t.Fatalf("expected invalid week length error, got claimed=%v err=%v", claimed, err)
	}
	claimed, err = sq.ClaimDigestWeek(ctx, db, "u1", "2026-01-05")
	if err != nil || !claimed {
		t.Fatalf("ClaimDigestWeek first: claimed=%v err=%v", claimed, err)
	}
	claimed2, err := sq.ClaimDigestWeek(ctx, db, "u1", "2026-01-05")
	if err != nil || claimed2 {
		t.Fatalf("ClaimDigestWeek duplicate: claimed=%v err=%v", claimed2, err)
	}
	// Invalid limit on digestPreferencesAfter.
	if _, err := sq.digestPreferencesAfter(ctx, db, "", 0); err == nil {
		t.Fatal("expected invalid limit error")
	}
	prefs, err := sq.DigestPreferences(ctx, db)
	if err != nil || len(prefs) != 1 {
		t.Fatalf("DigestPreferences: len=%d err=%v", len(prefs), err)
	}
	if err := sq.Dismiss(ctx, db, "u1", "missing"); err != nil {
		t.Fatalf("expected idempotent Dismiss, got %v", err)
	}
	if err := sq.MarkAllRead(ctx, db, "u1"); err != nil {
		t.Fatalf("MarkAllRead: %v", err)
	}
}
