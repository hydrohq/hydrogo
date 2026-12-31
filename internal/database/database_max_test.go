package database

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDatabaseHelpersMaxCoverage(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, SQLite, filepath.Join(t.TempDir(), "dbmax.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// WithTx / TxFromContext round-trip.
	if _, ok := TxFromContext(ctx); ok {
		t.Fatal("expected no tx on empty context")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	txCtx := WithTx(ctx, tx)
	if got, ok := TxFromContext(txCtx); !ok || got != tx {
		t.Fatal("expected tx recovered from context")
	}
	_ = tx.Rollback()

	// WithinQuery executes read query cleanly.
	tr := NewTransactor(db)
	var one int
	if err := tr.WithinQuery(ctx, func(q QueryExecutor) error {
		return q.QueryRowContext(ctx, "SELECT 1").Scan(&one)
	}); err != nil || one != 1 {
		t.Fatalf("WithinQuery = (%d, %v), want (1, nil)", one, err)
	}

	// prepareMySQLDSN adds required parameters cleanly.
	dsn, err := prepareMySQLDSN("user:pass@tcp(127.0.0.1:3306)/app")
	if err != nil || !strings.Contains(dsn, "parseTime=true") || !strings.Contains(dsn, "multiStatements=true") {
		t.Fatalf("prepareMySQLDSN = (%q, %v)", dsn, err)
	}
	if _, err := prepareMySQLDSN("://not-a-dsn"); err == nil {
		t.Fatal("expected invalid MySQL DSN error")
	}

	// PendingMigrations on synthetic migration FS.
	migFS := fstest.MapFS{
		"0001_init/migration.yaml": {Data: []byte("id: 0001_init\ntransactional:\n  sqlite: true\n")},
		"0001_init/sqlite.sql":     {Data: []byte("CREATE TABLE t1 (id TEXT PRIMARY KEY);\n")},
	}
	pending, err := PendingMigrations(ctx, db, SQLite, migFS, nil)
	if err != nil || len(pending) != 1 {
		t.Fatalf("PendingMigrations = (%v, %v), want 1 pending", pending, err)
	}
	if err := ApplyMigrations(ctx, db, SQLite, migFS); err != nil {
		t.Fatalf("ApplyMigrations: %v", err)
	}
	pendingAfter, err := PendingMigrations(ctx, db, SQLite, migFS, nil)
	if err != nil || len(pendingAfter) != 0 {
		t.Fatalf("PendingMigrations after apply = (%v, %v), want 0", pendingAfter, err)
	}

	// RunWeeklyMaintenance respects cancelled context without blocking.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	ran := false
	RunWeeklyMaintenance(cctx, func(context.Context) { ran = true })
	if ran {
		t.Fatal("expected cancelled RunWeeklyMaintenance not to fire")
	}

	// Reindex on SQLite.
	if err := Reindex(ctx, db, SQLite); err != nil {
		t.Fatalf("Reindex: %v", err)
	}

	// Schema normalization and identifier quoting helpers.
	if got := quoteMySQLIdentifier("a`b"); got != "`a``b`" {
		t.Fatalf("quoteMySQLIdentifier = %q", got)
	}
	if got := normalizeSchemaSQL("  CREATE   TABLE  a (id INT)  "); !strings.Contains(got, "CREATE TABLE") {
		t.Fatalf("normalizeSchemaSQL = %q", got)
	}
	if ids, err := BaselineGroupIDs(fstest.MapFS{}); err == nil && len(ids) != 0 {
		t.Fatalf("expected empty or error BaselineGroupIDs, got %v", ids)
	}
}
