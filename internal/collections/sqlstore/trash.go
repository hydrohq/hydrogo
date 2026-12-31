package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
)

func (s Store) snapshotToTrash(ctx context.Context, tenantID, collectionID, id string) error {
	var raw string
	var version int
	var created string
	sel := `SELECT data_json,version,created_at FROM hydro_collection_records WHERE tenant_id=` + s.p(1) + ` AND collection_id=` + s.p(2) + ` AND id=` + s.p(3)
	if err := s.row(ctx, sel, tenantID, collectionID, id).Scan(&raw, &version, &created); err != nil {
		return mapNoRows(err, collections.ErrRecordNotFound)
	}
	label := id
	if schema, err := s.GetSchema(ctx, collectionID); err == nil {
		var data map[string]any
		if json.Unmarshal([]byte(raw), &data) == nil {
			label = deriveTrashLabel(schema, data, id)
		}
	}
	if _, err := s.exec(ctx, `DELETE FROM hydro_collection_trash WHERE tenant_id=`+s.p(1)+` AND collection_id=`+s.p(2)+` AND id=`+s.p(3), tenantID, collectionID, id); err != nil {
		return err
	}
	deletedAt := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	deletedBy := collections.ActorFromContext(ctx)
	ins := `INSERT INTO hydro_collection_trash (tenant_id,collection_id,id,label,data_json,version,created_at,deleted_at,deleted_by) VALUES (` +
		s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `)`
	_, err := s.exec(ctx, ins, tenantID, collectionID, id, label, raw, version, created, deletedAt, deletedBy)
	return err
}

func deriveTrashLabel(schema collections.Schema, data map[string]any, fallback string) string {
	for _, field := range schema.Fields {
		if field.Encrypted || field.Sequence != nil || field.Kind != collections.Text {
			continue
		}
		if text, ok := data[field.ID].(string); ok && strings.TrimSpace(text) != "" {
			text = strings.TrimSpace(text)
			if runes := []rune(text); len(runes) > 200 {
				return string(runes[:200])
			}
			return text
		}
	}
	for _, field := range schema.Fields {
		if field.Encrypted || field.Sequence == nil {
			continue
		}
		if text, ok := data[field.ID].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return fallback
}

func (s Store) ListTrashedRecords(ctx context.Context, collectionID string, cutoff time.Time, limit int) ([]collections.TrashedRecord, error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	var out []collections.TrashedRecord
	err := s.within(ctx, func(tx Store) error {
		tenantID, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		query := fmt.Sprintf(`SELECT id,label,version,created_at,deleted_at,deleted_by
			FROM hydro_collection_trash
			WHERE tenant_id=%s AND collection_id=%s AND deleted_at >= %s
			ORDER BY deleted_at DESC LIMIT %s`, tx.p(1), tx.p(2), tx.p(3), tx.p(4))
		var cutoffArg any = cutoff.UTC().Format("2006-01-02T15:04:05.000000000Z")
		if tx.Dialect == "postgres" {
			cutoffArg = cutoff.UTC()
		}
		rows, err := tx.rows(ctx, query, tenantID, collectionID, cutoffArg, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]collections.TrashedRecord, 0)
		for rows.Next() {
			var item collections.TrashedRecord
			var createdRaw, deletedRaw any
			item.CollectionID = collectionID
			if err := rows.Scan(&item.ID, &item.Label, &item.Version, &createdRaw, &deletedRaw, &item.DeletedBy); err != nil {
				return err
			}
			item.CreatedAt = parseAnyTime(createdRaw)
			item.DeletedAt = parseAnyTime(deletedRaw)
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func (s Store) GetTrashedRecord(ctx context.Context, collectionID, id string, cutoff time.Time) (collections.TrashedSnapshot, error) {
	var snap collections.TrashedSnapshot
	err := s.within(ctx, func(tx Store) error {
		tenantID, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		query := fmt.Sprintf(`SELECT label,data_json,version,created_at,deleted_at,deleted_by
			FROM hydro_collection_trash
			WHERE tenant_id=%s AND collection_id=%s AND id=%s AND deleted_at >= %s`, tx.p(1), tx.p(2), tx.p(3), tx.p(4))
		var cutoffArg any = cutoff.UTC().Format("2006-01-02T15:04:05.000000000Z")
		if tx.Dialect == "postgres" {
			cutoffArg = cutoff.UTC()
		}
		var raw string
		var createdRaw, deletedRaw any
		snap.ID = id
		snap.CollectionID = collectionID
		if err := tx.row(ctx, query, tenantID, collectionID, id, cutoffArg).Scan(&snap.Label, &raw, &snap.Version, &createdRaw, &deletedRaw, &snap.DeletedBy); err != nil {
			return mapNoRows(err, collections.ErrTrashNotFound)
		}
		if err := json.Unmarshal([]byte(raw), &snap.Data); err != nil {
			return errors.New("stored trashed record is invalid")
		}
		snap.CreatedAt = parseAnyTime(createdRaw)
		snap.DeletedAt = parseAnyTime(deletedRaw)
		return nil
	})
	return snap, err
}

func (s Store) PurgeTrashedRecord(ctx context.Context, collectionID, id string) error {
	return s.within(ctx, func(tx Store) error {
		tenantID, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		res, err := tx.exec(ctx, `DELETE FROM hydro_collection_trash WHERE tenant_id=`+tx.p(1)+` AND collection_id=`+tx.p(2)+` AND id=`+tx.p(3), tenantID, collectionID, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return collections.ErrTrashNotFound
		}
		return nil
	})
}

// PurgeExpiredTrash deletes soft-deleted snapshots older than before.
func (s Store) PurgeExpiredTrash(ctx context.Context, before time.Time) (int64, error) {
	var deleted int64
	err := s.within(ctx, func(tx Store) error {
		tenantID, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		var cutoffArg any = before.UTC().Format("2006-01-02T15:04:05.000000000Z")
		if tx.Dialect == "postgres" {
			cutoffArg = before.UTC()
		}
		res, err := tx.exec(ctx, `DELETE FROM hydro_collection_trash WHERE tenant_id=`+tx.p(1)+` AND deleted_at < `+tx.p(2), tenantID, cutoffArg)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		deleted = n
		return nil
	})
	return deleted, err
}

func parseAnyTime(raw any) time.Time {
	switch v := raw.(type) {
	case time.Time:
		return v.UTC()
	case string:
		t, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(v))
		return t.UTC()
	case []byte:
		t, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(v)))
		return t.UTC()
	default:
		_ = sql.ErrNoRows
		return time.Time{}
	}
}
