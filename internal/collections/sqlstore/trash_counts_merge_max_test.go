package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

func openMaxStore(t *testing.T) (Store, context.Context) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "col-max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	scope, _ := tenant.NewScope("tenant-max", "max")
	scopedCtx := tenant.WithScope(ctx, scope)
	s := Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	return s, scopedCtx
}

func TestTrashCountsAndRepointMaxCoverage(t *testing.T) {
	s, ctx := openMaxStore(t)

	companies := collections.Schema{
		ID:    "companies",
		Label: "Companies",
		Fields: []collections.Field{
			{ID: "name", Label: "Name", Kind: collections.Text},
			{ID: "tier", Label: "Tier", Kind: collections.Text},
			{ID: "code", Label: "Code", Kind: collections.Text, Sequence: &collections.Sequence{Prefix: "CO-", Pad: 3}},
		},
	}
	deals := collections.Schema{
		ID:    "deals",
		Label: "Deals",
		Fields: []collections.Field{
			{ID: "title", Label: "Title", Kind: collections.Text},
			{ID: "company", Label: "Company", Kind: collections.Relation, Relation: "companies"},
			{ID: "partners", Label: "Partners", Kind: collections.RelationMany, Relation: "companies"},
		},
	}
	if err := s.CreateSchema(ctx, companies); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSchema(ctx, deals); err != nil {
		t.Fatal(err)
	}

	for _, row := range []struct {
		id, name, tier, code string
	}{
		{"c1", "Acme One", "gold", "CO-001"},
		{"c2", "Beta Two", "silver", "CO-002"},
		{"c3", "Gamma Three", "gold", "CO-003"},
	} {
		if _, err := s.SaveRecord(ctx, "companies", row.id, map[string]any{"name": row.name, "tier": row.tier, "code": row.code}, nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SaveRecord(ctx, "deals", "d1", map[string]any{
		"title":    "Big Deal",
		"company":  "c1",
		"partners": []any{"c1", "c2"},
	}, nil, 0); err != nil {
		t.Fatal(err)
	}

	// CountMatches with empty, AND, AnyOf groups.
	counts, err := s.CountMatches(ctx, "companies", collections.Query{}, []collections.MatchCountGroup{
		{},
		{Where: []collections.Condition{{Field: "tier", Op: collections.Equals, Value: "gold", Typed: "gold", Kind: collections.Text}}},
		{AnyOf: []collections.Condition{
			{Field: "tier", Op: collections.Equals, Value: "silver", Typed: "silver", Kind: collections.Text},
			{Field: "name", Op: collections.Equals, Value: "Gamma Three", Typed: "Gamma Three", Kind: collections.Text},
		}},
	})
	if err != nil || len(counts) != 3 || counts[0] != 3 || counts[1] != 2 || counts[2] != 2 {
		t.Fatalf("CountMatches = %v err=%v, want [3 2 2]", counts, err)
	}
	if empty, err := s.CountMatches(ctx, "companies", collections.Query{}, nil); err != nil || empty != nil {
		t.Fatalf("empty CountMatches = %v err=%v", empty, err)
	}

	// RepointIncomingRelations c1 -> c2 (deduplicates partners to [c2] and updates company to c2).
	repointed, err := s.RepointIncomingRelations(ctx, "companies", "c1", "c2")
	if err != nil || repointed != 1 {
		t.Fatalf("RepointIncomingRelations = (%d, %v), want (1, nil)", repointed, err)
	}
	deal, err := s.GetRecord(ctx, "deals", "d1")
	if err != nil {
		t.Fatal(err)
	}
	if deal.Data["company"] != "c2" {
		t.Fatalf("expected company repointed to c2, got %v", deal.Data["company"])
	}
	if partners, ok := deal.Data["partners"].([]any); !ok || len(partners) != 1 || partners[0] != "c2" {
		t.Fatalf("expected deduplicated partners [c2], got %#v", deal.Data["partners"])
	}

	// Trash lifecycle: snapshot, list, get, purge, purge expired.
	if err := s.within(ctx, func(tx Store) error {
		return tx.snapshotToTrash(ctx, "tenant-max", "companies", "c3")
	}); err != nil {
		t.Fatalf("snapshotToTrash: %v", err)
	}
	cutoff := time.Now().UTC().Add(-time.Hour)
	trashed, err := s.ListTrashedRecords(ctx, "companies", cutoff, 0)
	if err != nil || len(trashed) != 1 || trashed[0].Label != "Gamma Three" {
		t.Fatalf("ListTrashedRecords = %+v err=%v", trashed, err)
	}
	snap, err := s.GetTrashedRecord(ctx, "companies", "c3", cutoff)
	if err != nil || snap.Data["name"] != "Gamma Three" {
		t.Fatalf("GetTrashedRecord = %+v err=%v", snap, err)
	}
	if _, err := s.GetTrashedRecord(ctx, "companies", "missing", cutoff); !errors.Is(err, collections.ErrTrashNotFound) {
		t.Fatalf("missing GetTrashedRecord err = %v", err)
	}
	if err := s.PurgeTrashedRecord(ctx, "companies", "c3"); err != nil {
		t.Fatalf("PurgeTrashedRecord: %v", err)
	}
	if err := s.PurgeTrashedRecord(ctx, "companies", "c3"); !errors.Is(err, collections.ErrTrashNotFound) {
		t.Fatalf("second PurgeTrashedRecord err = %v", err)
	}
	if err := s.within(ctx, func(tx Store) error {
		return tx.snapshotToTrash(ctx, "tenant-max", "companies", "c2")
	}); err != nil {
		t.Fatal(err)
	}
	purged, err := s.PurgeExpiredTrash(ctx, time.Now().UTC().Add(time.Minute))
	if err != nil || purged != 1 {
		t.Fatalf("PurgeExpiredTrash = (%d, %v), want (1, nil)", purged, err)
	}

	// Unit checks on pure helpers.
	if lbl := deriveTrashLabel(companies, map[string]any{"code": "CO-999"}, "fb"); lbl != "CO-999" {
		t.Fatalf("sequence fallback label = %q", lbl)
	}
	if countValue(int64(5)) != 5 || countValue(int32(3)) != 3 || countValue(uint64(4)) != 4 || countValue(float64(6.9)) != 6 || countValue([]byte("7")) != 7 || countValue("8.2") != 8 || countValue(struct{}{}) != 0 {
		t.Fatal("countValue conversion mismatch")
	}
	if parseAnyTime(time.Now()).IsZero() || parseAnyTime([]byte("2026-12-31T10:00:00Z")).IsZero() || !parseAnyTime(999).IsZero() {
		t.Fatal("parseAnyTime mismatch")
	}
	if name := mysqlAdvisoryLockName("tenant-max:deals"); name == "" || len(name) > 64 {
		t.Fatalf("unexpected mysqlAdvisoryLockName: %q", name)
	}
	unlock, err := s.AdvisoryLock(ctx, "deals")
	if err != nil {
		t.Fatalf("SQLite AdvisoryLock: %v", err)
	}
	unlock()
	release, _, err := s.AdvisoryLockSession(ctx, "deals")
	if err != nil {
		t.Fatalf("SQLite AdvisoryLockSession: err=%v", err)
	}
	release()
}
