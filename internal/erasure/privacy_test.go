package erasure

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func openPrivacyTestDB(t *testing.T, name string) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, "file:"+name+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, tid := range []string{"tenant-a", "tenant-b"} {
		_, err := db.ExecContext(ctx, `INSERT INTO hydro_collections (tenant_id, id, label, schema_json, version, created_at, updated_at) VALUES (?, 'patients', 'Patients', '{}', 1, ?, ?)`, tid, now, now)
		if err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func seedPrivacyRecord(t *testing.T, db *sql.DB, tenantID, id, updatedAt string, data map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `INSERT INTO hydro_collection_records (tenant_id, collection_id, id, data_json, version, created_at, updated_at) VALUES (?, 'patients', ?, ?, 1, ?, ?)`, tenantID, id, string(encoded), updatedAt, updatedAt); err != nil {
		t.Fatal(err)
	}
}

func TestRetentionLegalHoldDSARAndMasking(t *testing.T) {
	ctx := context.Background()
	db := openPrivacyTestDB(t, "erasure-privacy")

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	expired := now.Add(-100 * 24 * time.Hour).Format(time.RFC3339)
	recent := now.Add(-5 * 24 * time.Hour).Format(time.RFC3339)

	seedPrivacyRecord(t, db, "tenant-a", "rec-expired-free", expired, map[string]any{
		"email":      "alice@example.com",
		"phone":      "+905551112233",
		"legal_hold": false,
		"note":       "regular",
	})
	seedPrivacyRecord(t, db, "tenant-a", "rec-expired-held", expired, map[string]any{
		"email":      "bob@example.com",
		"phone":      "+905559998877",
		"legal_hold": true,
		"note":       "tax audit dispute",
	})
	seedPrivacyRecord(t, db, "tenant-a", "rec-recent", recent, map[string]any{
		"email":      "alice@example.com",
		"legal_hold": false,
	})
	seedPrivacyRecord(t, db, "tenant-b", "rec-other-tenant", expired, map[string]any{
		"email": "alice@example.com",
	})

	// 1. Collection-level LegalHold blocks everything
	heldPolicy := RetentionPolicy{
		CollectionID:   "patients",
		RetentionDays:  30,
		LegalHold:      true,
		LegalHoldField: "legal_hold",
		PIIFields:      []string{"email", "phone"},
	}
	heldReport, err := ApplyRetention(ctx, db, database.SQLite, "tenant-a", heldPolicy, now, false)
	if err != nil {
		t.Fatalf("ApplyRetention (held) failed: %v", err)
	}
	if heldReport.SkippedLegalHold != 2 || heldReport.Anonymized != 0 || heldReport.Deleted != 0 {
		t.Fatalf("expected legal hold to skip both expired rows, got %+v", heldReport)
	}

	// 2. DSAR export isolates tenant-a and finds alice's 2 records (not tenant-b)
	bundle, err := ExportDSARBundle(ctx, db, database.SQLite, "tenant-a", "Alice@Example.com", []DSARSpec{{
		CollectionID:  "patients",
		SubjectFields: []string{"email"},
	}})
	if err != nil {
		t.Fatalf("ExportDSARBundle failed: %v", err)
	}
	if bundle.TotalRecords != 2 || len(bundle.Collections["patients"]) != 2 {
		t.Fatalf("expected 2 tenant-a records in DSAR bundle, got %+v", bundle)
	}

	// 3. Record-level LegalHold skips bob while anonymizing alice's expired record
	policy := heldPolicy
	policy.LegalHold = false
	report, err := ApplyRetention(ctx, db, database.SQLite, "tenant-a", policy, now, false)
	if err != nil {
		t.Fatalf("ApplyRetention failed: %v", err)
	}
	if report.Anonymized != 1 || report.SkippedLegalHold != 1 {
		t.Fatalf("expected 1 anonymized + 1 skipped legal hold, got %+v", report)
	}

	var anonymizedJSON string
	if err := db.QueryRowContext(ctx, `SELECT data_json FROM hydro_collection_records WHERE tenant_id = 'tenant-a' AND id = 'rec-expired-free'`).Scan(&anonymizedJSON); err != nil {
		t.Fatal(err)
	}
	var anonymizedMap map[string]any
	_ = json.Unmarshal([]byte(anonymizedJSON), &anonymizedMap)
	if anonymizedMap["email"] != "[redacted]" || anonymizedMap["phone"] != "[redacted]" || anonymizedMap["note"] != "regular" {
		t.Fatalf("unexpected anonymized payload: %+v", anonymizedMap)
	}

	// 4. Snapshot masking fails closed without confirmation, succeeds deterministically with confirmNonProd
	rules := []MaskingRule{{
		CollectionID: "patients",
		PIIFields:    map[string]string{"email": "email", "phone": "phone"},
	}}
	if _, err := MaskCollectionSnapshot(ctx, db, database.SQLite, "tenant-b", rules, "staging-salt", false); !errors.Is(err, ErrProductionMaskingBlocked) {
		t.Fatalf("expected ErrProductionMaskingBlocked, got %v", err)
	}
	masked, err := MaskCollectionSnapshot(ctx, db, database.SQLite, "tenant-b", rules, "staging-salt", true)
	if err != nil || masked != 1 {
		t.Fatalf("expected 1 masked tenant-b record, got count=%d err=%v", masked, err)
	}
	var maskedJSON string
	if err := db.QueryRowContext(ctx, `SELECT data_json FROM hydro_collection_records WHERE tenant_id = 'tenant-b' AND id = 'rec-other-tenant'`).Scan(&maskedJSON); err != nil {
		t.Fatal(err)
	}
	if maskedJSON == `{"email":"alice@example.com"}` {
		t.Fatalf("expected tenant-b email to be masked, got %s", maskedJSON)
	}
}
