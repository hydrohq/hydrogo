package erasure

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
)

// DSARSpec identifies which fields in a collection may match a data subject identifier.
type DSARSpec struct {
	CollectionID  string
	SubjectFields []string
}

// DSARRecord captures a matched record inside a tenant-isolated portability bundle.
type DSARRecord struct {
	ID        string         `json:"id"`
	CreatedAt string         `json:"created_at"`
	UpdatedAt string         `json:"updated_at"`
	Data      map[string]any `json:"data"`
}

// DSARBundle contains all collection records belonging to a data subject inside a single tenant.
type DSARBundle struct {
	TenantID     string                  `json:"tenant_id"`
	Subject      string                  `json:"subject"`
	GeneratedAt  time.Time               `json:"generated_at"`
	TotalRecords int                     `json:"total_records"`
	Collections  map[string][]DSARRecord `json:"collections"`
}

// ExportDSARBundle collects tenant-scoped collection records matching subject into a portable bundle.
// When a collection declares encrypted fields, the optional KeyProvider is required: encrypted
// values are decrypted with the collection schema and hidden _bidx_* blind-index keys are stripped.
// Missing encryption material fails closed instead of exporting ciphertext.
func ExportDSARBundle(ctx context.Context, db *sql.DB, dialect database.Dialect, tenantID, subject string, specs []DSARSpec, providers ...collections.KeyProvider) (DSARBundle, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tenantID = strings.TrimSpace(tenantID)
	normalizedSubject := strings.ToLower(strings.TrimSpace(subject))
	if tenantID == "" || normalizedSubject == "" {
		return DSARBundle{}, errors.New("tenant_id and subject are required for DSAR export")
	}
	if db == nil {
		return DSARBundle{}, errors.New("erasure database is required")
	}
	var provider collections.KeyProvider
	if len(providers) > 0 {
		provider = providers[0]
	}

	bundle := DSARBundle{
		TenantID:    tenantID,
		Subject:     strings.TrimSpace(subject),
		GeneratedAt: time.Now().UTC(),
		Collections: make(map[string][]DSARRecord),
	}

	for _, spec := range specs {
		colID := strings.TrimSpace(spec.CollectionID)
		if colID == "" || len(spec.SubjectFields) == 0 {
			continue
		}
		schema, err := loadCollectionSchema(ctx, db, dialect, tenantID, colID)
		if err != nil {
			return DSARBundle{}, err
		}
		if collections.HasEncryptedFields(schema) && provider == nil {
			return DSARBundle{}, fmt.Errorf("%w: collection %s has encrypted fields", collections.ErrEncryptionKeyMissing, colID)
		}
		query := `SELECT id, data_json, created_at, updated_at FROM hydro_collection_records WHERE tenant_id = ? AND collection_id = ? ORDER BY id ASC`
		if dialect == database.Postgres {
			query = `SELECT id, data_json, created_at, updated_at FROM hydro_collection_records WHERE tenant_id = $1 AND collection_id = $2 ORDER BY id ASC`
		}
		rows, err := db.QueryContext(ctx, query, tenantID, colID)
		if err != nil {
			return DSARBundle{}, err
		}
		var matched []DSARRecord
		for rows.Next() {
			var id, rawJSON, createdAt, updatedAt string
			if err := rows.Scan(&id, &rawJSON, &createdAt, &updatedAt); err != nil {
				_ = rows.Close()
				return DSARBundle{}, err
			}
			var data map[string]any
			if err := json.Unmarshal([]byte(rawJSON), &data); err != nil || data == nil {
				continue
			}
			data, err = decryptDSARData(schema, provider, tenantID, colID, data)
			if err != nil {
				_ = rows.Close()
				return DSARBundle{}, fmt.Errorf("decrypt DSAR collection %s record %s: %w", colID, id, err)
			}
			stripBlindIndexFields(data)
			if recordMatchesSubject(data, spec.SubjectFields, normalizedSubject) {
				matched = append(matched, DSARRecord{
					ID:        id,
					CreatedAt: createdAt,
					UpdatedAt: updatedAt,
					Data:      data,
				})
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return DSARBundle{}, err
		}
		_ = rows.Close()
		if len(matched) > 0 {
			bundle.Collections[colID] = matched
			bundle.TotalRecords += len(matched)
		}
	}
	return bundle, nil
}

func loadCollectionSchema(ctx context.Context, db *sql.DB, dialect database.Dialect, tenantID, collectionID string) (collections.Schema, error) {
	query := `SELECT schema_json FROM hydro_collections WHERE tenant_id = ? AND id = ?`
	if dialect == database.Postgres {
		query = `SELECT schema_json FROM hydro_collections WHERE tenant_id = $1 AND id = $2`
	}
	var raw string
	err := db.QueryRowContext(ctx, query, tenantID, collectionID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return collections.Schema{ID: collectionID}, nil
	}
	if err != nil {
		return collections.Schema{}, err
	}
	var schema collections.Schema
	if err := json.Unmarshal([]byte(raw), &schema); err != nil {
		return collections.Schema{}, fmt.Errorf("decode collection schema %s: %w", collectionID, err)
	}
	if schema.ID == "" {
		schema.ID = collectionID
	}
	return schema, nil
}

// decryptDSARData opens encrypted fields using the declared schema and also
// fail-closes on v1:* envelopes found in records whose schema was not synced.
func decryptDSARData(schema collections.Schema, provider collections.KeyProvider, tenantID, collectionID string, data map[string]any) (map[string]any, error) {
	if collections.HasEncryptedFields(schema) {
		if provider == nil {
			return nil, fmt.Errorf("%w: collection %s has encrypted fields", collections.ErrEncryptionKeyMissing, collectionID)
		}
		decrypted, err := collections.DecryptRecordData(schema, provider, tenantID, data)
		if err != nil {
			return nil, err
		}
		data = decrypted
	}
	for key, val := range data {
		text, ok := val.(string)
		if !ok || !collections.IsEncryptedValue(text) {
			continue
		}
		if provider == nil {
			return nil, fmt.Errorf("%w: collection %s field %s is encrypted", collections.ErrEncryptionKeyMissing, collectionID, key)
		}
		plain, err := collections.DecryptFieldValue(provider, tenantID, collectionID, key, text)
		if err != nil {
			return nil, err
		}
		data[key] = plain
	}
	return data, nil
}

func stripBlindIndexFields(data map[string]any) {
	for key := range data {
		if strings.HasPrefix(key, "_bidx_") {
			delete(data, key)
		}
	}
}

func recordMatchesSubject(data map[string]any, fields []string, normalizedSubject string) bool {
	for _, field := range fields {
		val, ok := data[field]
		if !ok || val == nil {
			continue
		}
		if strings.ToLower(strings.TrimSpace(fmt.Sprint(val))) == normalizedSubject {
			return true
		}
	}
	return false
}
