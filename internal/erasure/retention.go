package erasure

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

// RetentionMode controls whether expired records are PII-redacted or deleted outright.
type RetentionMode string

const (
	RetentionAnonymize RetentionMode = "anonymize"
	RetentionDelete    RetentionMode = "delete"
)

// RetentionPolicy defines collection-level expiration and legal-hold rules.
type RetentionPolicy struct {
	CollectionID   string
	RetentionDays  int
	LegalHold      bool
	LegalHoldField string
	PIIFields      []string
	Mode           RetentionMode
}

// RetentionReport summarizes one retention enforcement sweep.
type RetentionReport struct {
	CollectionID     string `json:"collection_id"`
	Scanned          int    `json:"scanned"`
	Anonymized       int    `json:"anonymized"`
	Deleted          int    `json:"deleted"`
	SkippedLegalHold int    `json:"skipped_legal_hold"`
	DryRun           bool   `json:"dry_run"`
}

// ApplyRetention scans expired records in hydro_collection_records for tenantID and either
// anonymizes PII fields or deletes rows unless exempted by a collection or record-level legal hold.
// The matching hydro_collection_revisions rows are redacted or deleted in the same scope so
// old PII versions cannot survive a retention sweep.
func ApplyRetention(ctx context.Context, db *sql.DB, dialect database.Dialect, tenantID string, policy RetentionPolicy, now time.Time, dryRun bool) (RetentionReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tenantID = strings.TrimSpace(tenantID)
	collectionID := strings.TrimSpace(policy.CollectionID)
	if tenantID == "" || collectionID == "" {
		return RetentionReport{}, errors.New("tenant_id and collection_id are required")
	}
	if policy.RetentionDays <= 0 {
		return RetentionReport{}, errors.New("retention_days must be greater than zero")
	}
	if db == nil {
		return RetentionReport{}, errors.New("erasure database is required")
	}
	mode := policy.Mode
	if mode == "" {
		mode = RetentionAnonymize
	}
	if mode != RetentionAnonymize && mode != RetentionDelete {
		return RetentionReport{}, fmt.Errorf("unsupported retention mode %q", policy.Mode)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	cutoff := now.UTC().Add(-time.Duration(policy.RetentionDays) * 24 * time.Hour)

	query := `SELECT id, data_json, version, updated_at FROM hydro_collection_records WHERE tenant_id = ? AND collection_id = ? ORDER BY id ASC`
	if dialect == database.Postgres {
		query = `SELECT id, data_json, version, updated_at FROM hydro_collection_records WHERE tenant_id = $1 AND collection_id = $2 ORDER BY id ASC`
	}
	rows, err := db.QueryContext(ctx, query, tenantID, collectionID)
	if err != nil {
		return RetentionReport{}, err
	}
	type candidate struct {
		id      string
		data    map[string]any
		version int
	}
	var report RetentionReport
	report.CollectionID = collectionID
	report.DryRun = dryRun

	var candidates []candidate
	for rows.Next() {
		var id, rawJSON, rawUpdated string
		var version int
		if err := rows.Scan(&id, &rawJSON, &version, &rawUpdated); err != nil {
			_ = rows.Close()
			return RetentionReport{}, err
		}
		report.Scanned++
		updatedAt, err := parseRecordTimestamp(rawUpdated)
		if err != nil || !updatedAt.Before(cutoff) {
			continue
		}
		if policy.LegalHold {
			report.SkippedLegalHold++
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(rawJSON), &data); err != nil || data == nil {
			continue
		}
		if policy.LegalHoldField != "" {
			if held, ok := data[policy.LegalHoldField].(bool); ok && held {
				report.SkippedLegalHold++
				continue
			}
		}
		candidates = append(candidates, candidate{id: id, data: data, version: version})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return RetentionReport{}, err
	}
	_ = rows.Close()

	stamp := now.UTC().Format(time.RFC3339)
	for _, rec := range candidates {
		if mode == RetentionDelete {
			if !dryRun {
				delRevisions := `DELETE FROM hydro_collection_revisions WHERE tenant_id = ? AND collection_id = ? AND record_id = ?`
				if dialect == database.Postgres {
					delRevisions = `DELETE FROM hydro_collection_revisions WHERE tenant_id = $1 AND collection_id = $2 AND record_id = $3`
				}
				if _, err := db.ExecContext(ctx, delRevisions, tenantID, collectionID, rec.id); err != nil {
					return RetentionReport{}, err
				}
				delQuery := `DELETE FROM hydro_collection_records WHERE tenant_id = ? AND collection_id = ? AND id = ?`
				if dialect == database.Postgres {
					delQuery = `DELETE FROM hydro_collection_records WHERE tenant_id = $1 AND collection_id = $2 AND id = $3`
				}
				if _, err := db.ExecContext(ctx, delQuery, tenantID, collectionID, rec.id); err != nil {
					return RetentionReport{}, err
				}
				delTrash := `DELETE FROM hydro_collection_trash WHERE tenant_id = ? AND collection_id = ? AND id = ?`
				if dialect == database.Postgres {
					delTrash = `DELETE FROM hydro_collection_trash WHERE tenant_id = $1 AND collection_id = $2 AND id = $3`
				}
				if _, err := db.ExecContext(ctx, delTrash, tenantID, collectionID, rec.id); err != nil {
					return RetentionReport{}, err
				}
			}
			report.Deleted++
			continue
		}
		redactPIIFields(rec.data, policy.PIIFields)
		rec.data["_anonymized_at"] = stamp
		if !dryRun {
			encoded, err := json.Marshal(rec.data)
			if err != nil {
				return RetentionReport{}, err
			}
			updQuery := `UPDATE hydro_collection_records SET data_json = ?, version = version + 1, updated_at = ? WHERE tenant_id = ? AND collection_id = ? AND id = ?`
			if dialect == database.Postgres {
				updQuery = `UPDATE hydro_collection_records SET data_json = $1, version = version + 1, updated_at = $2 WHERE tenant_id = $3 AND collection_id = $4 AND id = $5`
			}
			if _, err := db.ExecContext(ctx, updQuery, string(encoded), stamp, tenantID, collectionID, rec.id); err != nil {
				return RetentionReport{}, err
			}
			if err := redactRetentionRevisions(ctx, db, dialect, tenantID, collectionID, rec.id, policy.PIIFields); err != nil {
				return RetentionReport{}, err
			}
		}
		report.Anonymized++
	}
	return report, nil
}

// redactRetentionRevisions applies the same PII redaction to every stored
// revision of one record, scoped to the tenant and collection.
func redactRetentionRevisions(ctx context.Context, db *sql.DB, dialect database.Dialect, tenantID, collectionID, recordID string, fields []string) error {
	if len(fields) == 0 {
		return nil
	}
	query := `SELECT version, data_json FROM hydro_collection_revisions WHERE tenant_id = ? AND collection_id = ? AND record_id = ?`
	if dialect == database.Postgres {
		query = `SELECT version, data_json FROM hydro_collection_revisions WHERE tenant_id = $1 AND collection_id = $2 AND record_id = $3`
	}
	rows, err := db.QueryContext(ctx, query, tenantID, collectionID, recordID)
	if err != nil {
		return err
	}
	type revisionUpdate struct {
		version int
		raw     string
	}
	var updates []revisionUpdate
	for rows.Next() {
		var version int
		var raw string
		if err := rows.Scan(&version, &raw); err != nil {
			_ = rows.Close()
			return err
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(raw), &data); err != nil || data == nil {
			continue
		}
		changed := redactPIIFields(data, fields)
		if !changed {
			continue
		}
		encoded, err := json.Marshal(data)
		if err != nil {
			_ = rows.Close()
			return err
		}
		updates = append(updates, revisionUpdate{version: version, raw: string(encoded)})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for _, upd := range updates {
		updQuery := `UPDATE hydro_collection_revisions SET data_json = ? WHERE tenant_id = ? AND collection_id = ? AND record_id = ? AND version = ?`
		if dialect == database.Postgres {
			updQuery = `UPDATE hydro_collection_revisions SET data_json = $1 WHERE tenant_id = $2 AND collection_id = $3 AND record_id = $4 AND version = $5`
		}
		if _, err := db.ExecContext(ctx, updQuery, upd.raw, tenantID, collectionID, recordID, upd.version); err != nil {
			return err
		}
	}
	return nil
}

// redactPIIFields masks each PII field and removes its blind-index shadow
// key (_bidx_<field>) from the same JSON object. Leaving the HMAC digest behind
// would let a waiter link the anonymized row to a known plaintext guess even
// though the encrypted value itself was redacted.
func redactPIIFields(data map[string]any, fields []string) bool {
	changed := false
	for _, fieldID := range fields {
		if fieldID == "" {
			continue
		}
		if _, exists := data[fieldID]; exists {
			data[fieldID] = "[redacted]"
			changed = true
		}
		shadow := "_bidx_" + fieldID
		if _, exists := data[shadow]; exists {
			delete(data, shadow)
			changed = true
		}
	}
	return changed
}

func parseRecordTimestamp(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return t.UTC(), nil
	}
	return time.Parse("2006-01-02 15:04:05", trimmed)
}
