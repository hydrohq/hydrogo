package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/erasure"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestPrivacyCLIRetentionDSARAndMask(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hydro.db")
	ctDir := filepath.Join(dir, "content-types")
	if err := os.MkdirAll(ctDir, 0o750); err != nil {
		t.Fatal(err)
	}
	schemaYAML := `id: customers
label: Customers
retention_days: 30
legal_hold_field: legal_hold
fields:
  - {id: email, label: Email, kind: text, pii: true}
  - {id: full_name, label: Full Name, kind: text, pii: true}
  - {id: legal_hold, label: Legal Hold, kind: boolean}
`
	if err := os.WriteFile(filepath.Join(ctDir, "customers.yaml"), []byte(schemaYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgYAML := "database:\n  dialect: sqlite\n  dsn: " + dbPath + "\ncontent_types_dir: " + ctDir + "\n"
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	oldTS := time.Now().UTC().Add(-60 * 24 * time.Hour).Format(time.RFC3339)
	nowTS := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.ExecContext(ctx, `INSERT INTO hydro_collections (tenant_id, id, label, schema_json, version, created_at, updated_at) VALUES ('default', 'customers', 'Customers', '{}', 1, ?, ?)`, nowTS, nowTS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO hydro_collection_records (tenant_id, collection_id, id, data_json, version, created_at, updated_at) VALUES ('default', 'customers', 'c1', '{"email":"user@example.com","full_name":"Jane Roe","legal_hold":false}', 1, ?, ?)`, oldTS, oldTS); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO hydro_collection_records (tenant_id, collection_id, id, data_json, version, created_at, updated_at) VALUES ('default', 'customers', 'c2', '{"email":"user@example.com","full_name":"Held User","legal_hold":true}', 1, ?, ?)`, oldTS, oldTS); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// 1. DSAR export via CLI
	var out, errBuf bytes.Buffer
	if err := run([]string{"privacy", "dsar", "--config", cfgPath, "--subject", "user@example.com"}, &bytes.Buffer{}, &out, &errBuf); err != nil {
		t.Fatalf("privacy dsar failed: %v (%s)", err, errBuf.String())
	}
	var dsar erasure.DSARBundle
	if err := json.Unmarshal(out.Bytes(), &dsar); err != nil || dsar.TotalRecords != 2 {
		t.Fatalf("unexpected dsar output: err=%v total=%d body=%s", err, dsar.TotalRecords, out.String())
	}

	// 2. Masking refuses without --confirm-non-prod
	if err := run([]string{"privacy", "mask", "--config", cfgPath}, &bytes.Buffer{}, &out, &errBuf); !errors.Is(err, erasure.ErrProductionMaskingBlocked) {
		t.Fatalf("expected ErrProductionMaskingBlocked without --confirm-non-prod, got %v", err)
	}

	// 3. Retention dry-run then live enforcement
	out.Reset()
	if err := run([]string{"privacy", "retention", "--config", cfgPath, "--dry-run"}, &bytes.Buffer{}, &out, &errBuf); err != nil {
		t.Fatalf("privacy retention dry-run failed: %v", err)
	}
	if !bytes.Contains(out.Bytes(), []byte(`"anonymized":1`)) || !bytes.Contains(out.Bytes(), []byte(`"skipped_legal_hold":1`)) {
		t.Fatalf("unexpected retention dry-run output: %s", out.String())
	}

	out.Reset()
	if err := run([]string{"privacy", "mask", "--config", cfgPath, "--confirm-non-prod", "--salt", "qa-salt"}, &bytes.Buffer{}, &out, &errBuf); err != nil {
		t.Fatalf("privacy mask failed: %v", err)
	}
	if !bytes.Contains(out.Bytes(), []byte(`"masked_records":2`)) {
		t.Fatalf("expected 2 masked records, got: %s", out.String())
	}
}
