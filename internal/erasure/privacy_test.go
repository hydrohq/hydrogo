package erasure

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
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
	seedPrivacyRevision(t, db, "tenant-a", "rec-expired-free", 1, expired, map[string]any{
		"email": "alice@example.com", "phone": "+905551112233", "note": "old version",
	})
	seedPrivacyRevision(t, db, "tenant-b", "rec-other-tenant", 1, expired, map[string]any{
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
	// Old revisions of the anonymized record must lose the same PII fields,
	// while another tenant's revision stays untouched.
	var revisionJSON string
	if err := db.QueryRowContext(ctx, `SELECT data_json FROM hydro_collection_revisions WHERE tenant_id = 'tenant-a' AND collection_id = 'patients' AND record_id = 'rec-expired-free' AND version = 1`).Scan(&revisionJSON); err != nil {
		t.Fatal(err)
	}
	var revisionData map[string]any
	_ = json.Unmarshal([]byte(revisionJSON), &revisionData)
	if revisionData["email"] != "[redacted]" || revisionData["phone"] != "[redacted]" || revisionData["note"] != "old version" {
		t.Fatalf("revision PII was not redacted: %+v", revisionData)
	}
	if err := db.QueryRowContext(ctx, `SELECT data_json FROM hydro_collection_revisions WHERE tenant_id = 'tenant-b' AND record_id = 'rec-other-tenant' AND version = 1`).Scan(&revisionJSON); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(revisionJSON, "alice@example.com") {
		t.Fatalf("other tenant revision unexpectedly changed: %s", revisionJSON)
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

func seedPrivacyRevision(t *testing.T, db *sql.DB, tenantID, recordID string, version int, createdAt string, data map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `INSERT INTO hydro_collection_revisions (tenant_id, collection_id, record_id, version, data_json, actor, created_at) VALUES (?, 'patients', ?, ?, ?, 'tester', ?)`, tenantID, recordID, version, string(encoded), createdAt); err != nil {
		t.Fatal(err)
	}
}

func TestRetentionDeleteRemovesOnlyMatchingTenantRevisions(t *testing.T) {
	ctx := context.Background()
	db := openPrivacyTestDB(t, "erasure-retention-delete")
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	expired := now.Add(-100 * 24 * time.Hour).Format(time.RFC3339)
	seedPrivacyRecord(t, db, "tenant-a", "rec-a", expired, map[string]any{"email": "a@example.com"})
	seedPrivacyRecord(t, db, "tenant-b", "rec-b", expired, map[string]any{"email": "b@example.com"})
	seedPrivacyRevision(t, db, "tenant-a", "rec-a", 1, expired, map[string]any{"email": "a@example.com"})
	seedPrivacyRevision(t, db, "tenant-b", "rec-b", 1, expired, map[string]any{"email": "b@example.com"})

	report, err := ApplyRetention(ctx, db, database.SQLite, "tenant-a", RetentionPolicy{
		CollectionID:  "patients",
		RetentionDays: 30,
		Mode:          RetentionDelete,
	}, now, false)
	if err != nil || report.Deleted != 1 {
		t.Fatalf("retention delete = %+v err=%v", report, err)
	}
	var recordsA, revisionsA, recordsB, revisionsB int
	for _, probe := range []struct {
		query string
		args  []any
		dest  *int
	}{
		{`SELECT COUNT(*) FROM hydro_collection_records WHERE tenant_id = ? AND collection_id = 'patients'`, []any{"tenant-a"}, &recordsA},
		{`SELECT COUNT(*) FROM hydro_collection_revisions WHERE tenant_id = ? AND collection_id = 'patients'`, []any{"tenant-a"}, &revisionsA},
		{`SELECT COUNT(*) FROM hydro_collection_records WHERE tenant_id = ? AND collection_id = 'patients'`, []any{"tenant-b"}, &recordsB},
		{`SELECT COUNT(*) FROM hydro_collection_revisions WHERE tenant_id = ? AND collection_id = 'patients'`, []any{"tenant-b"}, &revisionsB},
	} {
		if err := db.QueryRowContext(ctx, probe.query, probe.args...).Scan(probe.dest); err != nil {
			t.Fatal(err)
		}
	}
	if recordsA != 0 || revisionsA != 0 {
		t.Fatalf("tenant-a data survived delete: records=%d revisions=%d", recordsA, revisionsA)
	}
	if recordsB != 1 || revisionsB != 1 {
		t.Fatalf("tenant-b data was changed by tenant-a retention: records=%d revisions=%d", recordsB, revisionsB)
	}
}

func TestDSARExportDecryptsEncryptedFieldsAndStripsBlindIndexes(t *testing.T) {
	ctx := context.Background()
	db := openPrivacyTestDB(t, "erasure-dsar-encrypted")
	schema := collections.Schema{
		ID: "patients", Label: "Patients",
		Fields: []collections.Field{
			{ID: "email", Label: "Email", Kind: collections.Text, Encrypted: true, BlindIndex: true},
			{ID: "note", Label: "Note", Kind: collections.Text},
		},
	}
	encodedSchema, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	nowText := now.Format(time.RFC3339)
	if _, err := db.ExecContext(ctx, `UPDATE hydro_collections SET schema_json = ? WHERE tenant_id = 'tenant-a' AND id = 'patients'`, string(encodedSchema)); err != nil {
		t.Fatal(err)
	}
	provider, err := collections.NewStaticKeyProvider("v1", map[string]string{"v1": "0123456789abcdef0123456789abcdef"})
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := collections.EncryptRecordData(schema, provider, "tenant-a", map[string]any{
		"email": "alice@example.com",
		"note":  "regular",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sealed["_bidx_email"]; !ok {
		t.Fatal("test setup expected a blind-index shadow field")
	}
	seedPrivacyRecord(t, db, "tenant-a", "rec-encrypted", nowText, sealed)
	// Plaintext lookup must NOT match; after decryption the subject matches.
	specs := []DSARSpec{{CollectionID: "patients", SubjectFields: []string{"email"}}}

	if _, err := ExportDSARBundle(ctx, db, database.SQLite, "tenant-a", "alice@example.com", specs); !errors.Is(err, collections.ErrEncryptionKeyMissing) {
		t.Fatalf("DSAR without key provider = %v, want ErrEncryptionKeyMissing", err)
	}
	bundle, err := ExportDSARBundle(ctx, db, database.SQLite, "tenant-a", "alice@example.com", specs, provider)
	if err != nil {
		t.Fatalf("DSAR with key provider: %v", err)
	}
	if bundle.TotalRecords != 1 || len(bundle.Collections["patients"]) != 1 {
		t.Fatalf("expected decrypted subject match, got %+v", bundle)
	}
	data := bundle.Collections["patients"][0].Data
	if data["email"] != "alice@example.com" || data["note"] != "regular" {
		t.Fatalf("unexpected decrypted DSAR data: %+v", data)
	}
	for key := range data {
		if strings.HasPrefix(key, "_bidx_") {
			t.Fatalf("blind-index field leaked into DSAR export: %s", key)
		}
	}
	if strings.Contains(strings.Join([]string{fmtAny(data["email"])}, ""), "v1:") {
		t.Fatalf("ciphertext leaked into DSAR export: %+v", data)
	}
	// Even when the schema row is missing/unsynced, encrypted envelopes are
	// decrypted with the provider and never exported as ciphertext.
	if _, err := db.ExecContext(ctx, `UPDATE hydro_collections SET schema_json = '{}' WHERE tenant_id = 'tenant-a' AND id = 'patients'`); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportDSARBundle(ctx, db, database.SQLite, "tenant-a", "alice@example.com", specs); !errors.Is(err, collections.ErrEncryptionKeyMissing) {
		t.Fatalf("DSAR envelope without key provider = %v, want ErrEncryptionKeyMissing", err)
	}
	bundle, err = ExportDSARBundle(ctx, db, database.SQLite, "tenant-a", "alice@example.com", specs, provider)
	if err != nil || bundle.TotalRecords != 1 || bundle.Collections["patients"][0].Data["email"] != "alice@example.com" {
		t.Fatalf("schema-less DSAR decrypt = %+v err=%v", bundle, err)
	}
}

func fmtAny(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestRetentionAnonymizationStripsBlindIndexShadowsFromRecordsAndRevisions(t *testing.T) {
	ctx := context.Background()
	db := openPrivacyTestDB(t, "erasure-retention-bidx")
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	expired := now.Add(-100 * 24 * time.Hour).Format(time.RFC3339)
	seedPrivacyRecord(t, db, "tenant-a", "rec-bidx", expired, map[string]any{
		"email":       "alice@example.com",
		"_bidx_email": "hmac-digest-record",
		"_bidx_phone": "hmac-digest-phone",
		"note":        "regular",
	})
	seedPrivacyRevision(t, db, "tenant-a", "rec-bidx", 1, expired, map[string]any{
		"email":       "alice@example.com",
		"_bidx_email": "hmac-digest-revision",
		"note":        "old",
	})
	report, err := ApplyRetention(ctx, db, database.SQLite, "tenant-a", RetentionPolicy{
		CollectionID: "patients", RetentionDays: 30, PIIFields: []string{"email", "phone"}, Mode: RetentionAnonymize,
	}, now, false)
	if err != nil {
		t.Fatalf("ApplyRetention: %v", err)
	}
	if report.Anonymized != 1 {
		t.Fatalf("expected 1 anonymized record, got %+v", report)
	}
	var raw string
	var data map[string]any
	if err := db.QueryRowContext(ctx, `SELECT data_json FROM hydro_collection_records WHERE tenant_id = 'tenant-a' AND id = 'rec-bidx'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(raw), &data)
	if data["email"] != "[redacted]" || data["note"] != "regular" {
		t.Fatalf("PII not redacted: %+v", data)
	}
	if _, exists := data["_bidx_email"]; exists {
		t.Fatalf("record blind-index shadow survived anonymization: %+v", data)
	}
	if _, exists := data["_bidx_phone"]; exists {
		t.Fatalf("record phone blind-index shadow survived anonymization: %+v", data)
	}
	if err := db.QueryRowContext(ctx, `SELECT data_json FROM hydro_collection_revisions WHERE tenant_id = 'tenant-a' AND collection_id = 'patients' AND record_id = 'rec-bidx' AND version = 1`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	data = nil
	_ = json.Unmarshal([]byte(raw), &data)
	if data["email"] != "[redacted]" {
		t.Fatalf("revision PII not redacted: %+v", data)
	}
	if _, exists := data["_bidx_email"]; exists {
		t.Fatalf("revision blind-index shadow survived anonymization: %+v", data)
	}
}
