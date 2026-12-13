package erasure

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

// ErrProductionMaskingBlocked is returned fail-closed when non-production PII masking lacks explicit confirmation.
var ErrProductionMaskingBlocked = errors.New("erasure: PII masking requires explicit non-production confirmation")

// MaskingRule declares PII fields and field kinds (email, phone, text, ...) for one collection.
type MaskingRule struct {
	CollectionID string
	PIIFields    map[string]string
}

// MaskValue deterministically pseudonymizes sensitive PII values using a keyed SHA-256 digest.
func MaskValue(kind, raw, salt string) string {
	sum := sha256.Sum256([]byte(salt + ":" + strings.TrimSpace(raw)))
	shortHex := hex.EncodeToString(sum[:4])
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "email":
		return "masked-" + shortHex + "@redacted.invalid"
	case "phone", "tel":
		digits := binary.BigEndian.Uint32(sum[:4]) % 1000000
		return fmt.Sprintf("+00-000-%06d", digits)
	default:
		return "[masked:" + shortHex + "]"
	}
}

// MaskCollectionSnapshot pseudonymizes PII fields across non-production copies of hydro_collection_records.
func MaskCollectionSnapshot(ctx context.Context, db *sql.DB, dialect database.Dialect, tenantID string, rules []MaskingRule, salt string, confirmNonProd bool) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !confirmNonProd {
		return 0, ErrProductionMaskingBlocked
	}
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" || strings.TrimSpace(salt) == "" {
		return 0, errors.New("tenant_id and salt are required for snapshot masking")
	}
	if db == nil {
		return 0, errors.New("erasure database is required")
	}

	maskedCount := 0
	stamp := time.Now().UTC().Format(time.RFC3339)

	for _, rule := range rules {
		colID := strings.TrimSpace(rule.CollectionID)
		if colID == "" || len(rule.PIIFields) == 0 {
			continue
		}
		query := `SELECT id, data_json FROM hydro_collection_records WHERE tenant_id = ? AND collection_id = ? ORDER BY id ASC`
		if dialect == database.Postgres {
			query = `SELECT id, data_json FROM hydro_collection_records WHERE tenant_id = $1 AND collection_id = $2 ORDER BY id ASC`
		}
		rows, err := db.QueryContext(ctx, query, tenantID, colID)
		if err != nil {
			return maskedCount, err
		}
		type pendingMask struct {
			id   string
			json string
		}
		var updates []pendingMask
		for rows.Next() {
			var id, rawJSON string
			if err := rows.Scan(&id, &rawJSON); err != nil {
				_ = rows.Close()
				return maskedCount, err
			}
			var data map[string]any
			if err := json.Unmarshal([]byte(rawJSON), &data); err != nil || data == nil {
				continue
			}
			changed := false
			for fieldID, kind := range rule.PIIFields {
				val, exists := data[fieldID]
				if !exists || val == nil {
					continue
				}
				rawStr := strings.TrimSpace(fmt.Sprint(val))
				if rawStr == "" || rawStr == "[redacted]" {
					continue
				}
				data[fieldID] = MaskValue(kind, rawStr, salt)
				changed = true
			}
			if !changed {
				continue
			}
			encoded, err := json.Marshal(data)
			if err != nil {
				_ = rows.Close()
				return maskedCount, err
			}
			updates = append(updates, pendingMask{id: id, json: string(encoded)})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return maskedCount, err
		}
		_ = rows.Close()

		for _, upd := range updates {
			updQuery := `UPDATE hydro_collection_records SET data_json = ?, version = version + 1, updated_at = ? WHERE tenant_id = ? AND collection_id = ? AND id = ?`
			if dialect == database.Postgres {
				updQuery = `UPDATE hydro_collection_records SET data_json = $1, version = version + 1, updated_at = $2 WHERE tenant_id = $3 AND collection_id = $4 AND id = $5`
			}
			if _, err := db.ExecContext(ctx, updQuery, upd.json, stamp, tenantID, colID, upd.id); err != nil {
				return maskedCount, err
			}
			maskedCount++
		}
	}
	return maskedCount, nil
}
