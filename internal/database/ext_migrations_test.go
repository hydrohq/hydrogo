package database

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestValidateExtensionMigrationsFailClosed(t *testing.T) {
	// Missing ext_<namespace>_ prefix must fail closed.
	err := ValidateExtensionMigrations("billing", []ExtensionMigrationStep{{
		ID:       "0001_init",
		SQLite:   "CREATE TABLE invoices (id TEXT PRIMARY KEY);",
		Postgres: "CREATE TABLE invoices (id TEXT PRIMARY KEY); ALTER TABLE invoices ENABLE ROW LEVEL SECURITY; ALTER TABLE invoices FORCE ROW LEVEL SECURITY;",
		MySQL:    "CREATE TABLE invoices (id VARCHAR(64) PRIMARY KEY);",
	}})
	if !errors.Is(err, ErrExtensionTablePrefix) {
		t.Fatalf("expected ErrExtensionTablePrefix, got %v", err)
	}

	// Missing FORCE ROW LEVEL SECURITY in Postgres must fail closed.
	err = ValidateExtensionMigrations("billing", []ExtensionMigrationStep{{
		ID:       "0001_init",
		SQLite:   "CREATE TABLE ext_billing_ledger (id TEXT PRIMARY KEY);",
		Postgres: "CREATE TABLE ext_billing_ledger (id TEXT PRIMARY KEY); ALTER TABLE ext_billing_ledger ENABLE ROW LEVEL SECURITY;",
		MySQL:    "CREATE TABLE ext_billing_ledger (id VARCHAR(64) PRIMARY KEY);",
	}})
	if !errors.Is(err, ErrExtensionMissingRLS) {
		t.Fatalf("expected ErrExtensionMissingRLS, got %v", err)
	}

	// Valid ext_<namespace>_ + Postgres ENABLE/FORCE RLS passes.
	err = ValidateExtensionMigrations("billing", []ExtensionMigrationStep{{
		ID:       "0001_init",
		SQLite:   "CREATE TABLE ext_billing_ledger (id TEXT PRIMARY KEY);",
		Postgres: "CREATE TABLE ext_billing_ledger (id TEXT PRIMARY KEY); ALTER TABLE ext_billing_ledger ENABLE ROW LEVEL SECURITY; ALTER TABLE ext_billing_ledger FORCE ROW LEVEL SECURITY;",
		MySQL:    "CREATE TABLE ext_billing_ledger (id VARCHAR(64) PRIMARY KEY);",
	}})
	if err != nil {
		t.Fatalf("expected valid extension migration, got %v", err)
	}
}

func TestApplyExtensionMigrationsSQLite(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	specs := []RegisteredExtensionMigration{{
		Namespace: "clinic",
		Steps: []ExtensionMigrationStep{{
			ID:       "0001_ledger",
			SQLite:   "CREATE TABLE ext_clinic_ledger (id TEXT PRIMARY KEY, amount INTEGER NOT NULL);",
			Postgres: "CREATE TABLE ext_clinic_ledger (id TEXT PRIMARY KEY, amount BIGINT NOT NULL); ALTER TABLE ext_clinic_ledger ENABLE ROW LEVEL SECURITY; ALTER TABLE ext_clinic_ledger FORCE ROW LEVEL SECURITY;",
			MySQL:    "CREATE TABLE ext_clinic_ledger (id VARCHAR(64) PRIMARY KEY, amount BIGINT NOT NULL);",
		}},
	}}
	if err := ApplyExtensionMigrations(context.Background(), db, SQLite, specs); err != nil {
		t.Fatalf("ApplyExtensionMigrations failed: %v", err)
	}
	// Re-applying same checksum is idempotent.
	if err := ApplyExtensionMigrations(context.Background(), db, SQLite, specs); err != nil {
		t.Fatalf("idempotent re-apply failed: %v", err)
	}
	// Changing SQL checksum must fail closed.
	tampered := []RegisteredExtensionMigration{{
		Namespace: "clinic",
		Steps: []ExtensionMigrationStep{{
			ID:       "0001_ledger",
			SQLite:   "CREATE TABLE ext_clinic_ledger (id TEXT PRIMARY KEY, amount TEXT NOT NULL);",
			Postgres: specs[0].Steps[0].Postgres,
			MySQL:    specs[0].Steps[0].MySQL,
		}},
	}}
	if err := ApplyExtensionMigrations(context.Background(), db, SQLite, tampered); !errors.Is(err, ErrExtensionChecksumMismatch) {
		t.Fatalf("expected ErrExtensionChecksumMismatch, got %v", err)
	}
}
