package collections

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

// RotationReport summarizes a background encryption key rotation sweep.
type RotationReport struct {
	CollectionID string `json:"collection_id"`
	Scanned      int    `json:"scanned"`
	Rotated      int    `json:"rotated"`
	Skipped      int    `json:"skipped"`
}

func rewriteEncryptedQuery(schema Schema, provider KeyProvider, tenantID string, query Query) (Query, error) {
	fieldMap := make(map[string]Field, len(schema.Fields))
	for _, field := range schema.Fields {
		fieldMap[field.ID] = field
	}
	var needsRewrite bool
	for _, c := range query.Where {
		if field, ok := fieldMap[c.Field]; ok && field.Encrypted {
			needsRewrite = true
			break
		}
	}
	if !needsRewrite {
		for _, c := range query.AnyOf {
			if field, ok := fieldMap[c.Field]; ok && field.Encrypted {
				needsRewrite = true
				break
			}
		}
	}
	if !needsRewrite {
		return query, nil
	}
	if provider == nil {
		return Query{}, ErrEncryptionKeyMissing
	}
	keyID, _, blindKey, err := provider.ActiveKey()
	if err != nil {
		return Query{}, err
	}
	if len(blindKey) == 0 {
		return Query{}, ErrEncryptionKeyMissing
	}
	rewriteSlice := func(in []Condition) []Condition {
		out := append([]Condition(nil), in...)
		for i, c := range out {
			field, ok := fieldMap[c.Field]
			if !ok || !field.Encrypted {
				continue
			}
			digest := ComputeBlindIndex(blindKey, tenantID, schema.ID, c.Field, keyID, fmt.Sprint(c.Typed))
			out[i].Field = BlindIndexShadowKey(c.Field)
			out[i].Value = digest
			out[i].Typed = digest
		}
		return out
	}
	res := query
	res.Where = rewriteSlice(query.Where)
	res.AnyOf = rewriteSlice(query.AnyOf)
	return res, nil
}

// RotateCollectionKeys re-encrypts any collection records whose encrypted fields use an older key_id
// and updates their HMAC blind indexes to match provider.ActiveKey().
func RotateCollectionKeys(ctx context.Context, db *sql.DB, dialect database.Dialect, tenantID string, schema Schema, provider KeyProvider) (RotationReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !HasEncryptedFields(schema) {
		return RotationReport{CollectionID: schema.ID}, nil
	}
	if provider == nil {
		return RotationReport{}, ErrEncryptionKeyMissing
	}
	if db == nil {
		return RotationReport{}, errors.New("collections: rotation database is required")
	}

	selQuery := `SELECT id, data_json FROM hydro_collection_records WHERE tenant_id = ? AND collection_id = ? ORDER BY id ASC`
	if dialect == database.Postgres {
		selQuery = `SELECT id, data_json FROM hydro_collection_records WHERE tenant_id = $1 AND collection_id = $2 ORDER BY id ASC`
	}
	rows, err := db.QueryContext(ctx, selQuery, tenantID, schema.ID)
	if err != nil {
		return RotationReport{}, err
	}
	type rotatedRow struct {
		id       string
		dataJSON string
	}
	var report RotationReport
	report.CollectionID = schema.ID
	var pending []rotatedRow

	for rows.Next() {
		var id, rawJSON string
		if err := rows.Scan(&id, &rawJSON); err != nil {
			_ = rows.Close()
			return RotationReport{}, err
		}
		report.Scanned++
		var data map[string]any
		if err := json.Unmarshal([]byte(rawJSON), &data); err != nil || data == nil {
			report.Skipped++
			continue
		}
		updated, changed, err := RotateRecordData(schema, provider, tenantID, data)
		if err != nil {
			_ = rows.Close()
			return RotationReport{}, err
		}
		if !changed {
			report.Skipped++
			continue
		}
		encoded, err := json.Marshal(updated)
		if err != nil {
			_ = rows.Close()
			return RotationReport{}, err
		}
		pending = append(pending, rotatedRow{id: id, dataJSON: string(encoded)})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return RotationReport{}, err
	}
	_ = rows.Close()

	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	updQuery := `UPDATE hydro_collection_records SET data_json = ?, version = version + 1, updated_at = ? WHERE tenant_id = ? AND collection_id = ? AND id = ?`
	if dialect == database.Postgres {
		updQuery = `UPDATE hydro_collection_records SET data_json = $1, version = version + 1, updated_at = $2 WHERE tenant_id = $3 AND collection_id = $4 AND id = $5`
	}
	for _, row := range pending {
		if _, err := db.ExecContext(ctx, updQuery, row.dataJSON, stamp, tenantID, schema.ID, row.id); err != nil {
			return RotationReport{}, err
		}
		report.Rotated++
	}
	return report, nil
}
