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
func ExportDSARBundle(ctx context.Context, db *sql.DB, dialect database.Dialect, tenantID, subject string, specs []DSARSpec) (DSARBundle, error) {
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
