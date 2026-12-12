package sqlstore

import (
	"context"
	"errors"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestCrossStoreAfterSaveTxAtomicity(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if err := database.ApplyExtensionMigrations(ctx, db, database.SQLite, []database.RegisteredExtensionMigration{{
		Namespace: "ledger",
		Steps: []database.ExtensionMigrationStep{{
			ID:       "0001_entries",
			SQLite:   "CREATE TABLE ext_ledger_entries (id TEXT PRIMARY KEY, record_id TEXT NOT NULL);",
			Postgres: "CREATE TABLE ext_ledger_entries (id TEXT PRIMARY KEY, record_id TEXT NOT NULL); ALTER TABLE ext_ledger_entries ENABLE ROW LEVEL SECURITY; ALTER TABLE ext_ledger_entries FORCE ROW LEVEL SECURITY;",
			MySQL:    "CREATE TABLE ext_ledger_entries (id VARCHAR(64) PRIMARY KEY, record_id VARCHAR(64) NOT NULL);",
		}},
	}}); err != nil {
		t.Fatal(err)
	}

	store := Store{DB: db, Dialect: database.SQLite}
	var shouldFail bool
	svc := collections.Service{
		Repository: store,
		Hooks: &collections.RecordHooks{
			AfterSaveTx: func(txCtx context.Context, rec collections.Record) error {
				tx, ok := database.TxFromContext(txCtx)
				if !ok {
					return errors.New("missing active tx in AfterSaveTx")
				}
				if _, execErr := tx.ExecContext(txCtx, "INSERT INTO ext_ledger_entries (id, record_id) VALUES (?, ?)", "le-"+rec.ID, rec.ID); execErr != nil {
					return execErr
				}
				if shouldFail {
					return errors.New("forced ledger failure")
				}
				return nil
			},
		},
	}
	if err := svc.CreateSchema(ctx, collections.Schema{
		ID:     "orders",
		Label:  "Orders",
		Fields: []collections.Field{{ID: "code", Label: "Code", Kind: collections.Text, Required: true}},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Failure in AfterSaveTx rolls back BOTH collection record AND ext_ledger_entries row.
	shouldFail = true
	if _, err := svc.CreateRecord(ctx, "orders", map[string]any{"code": "ORD-FAIL"}); err == nil {
		t.Fatal("expected CreateRecord to fail when AfterSaveTx returns error")
	}
	var ledgerCount int
	recs, err := svc.ListRecords(ctx, "orders", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ext_ledger_entries").Scan(&ledgerCount)
	if len(recs) != 0 || ledgerCount != 0 {
		t.Fatalf("expected atomic rollback (0, 0), got collection=%d ledger=%d", len(recs), ledgerCount)
	}

	// 2. Success commits BOTH atomically.
	shouldFail = false
	saved, err := svc.CreateRecord(ctx, "orders", map[string]any{"code": "ORD-OK"})
	if err != nil {
		t.Fatalf("CreateRecord failed: %v", err)
	}
	if _, err := svc.GetRecord(ctx, "orders", saved.ID); err != nil {
		t.Fatalf("expected saved record in collections, got %v", err)
	}
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ext_ledger_entries WHERE record_id = ?", saved.ID).Scan(&ledgerCount)
	if ledgerCount != 1 {
		t.Fatalf("expected atomic commit (ledger=1), got ledger=%d", ledgerCount)
	}
}
