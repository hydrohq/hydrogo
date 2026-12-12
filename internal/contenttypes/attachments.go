package contenttypes

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

var (
	ErrAttachmentNotFound  = errors.New("attachment not found")
	ErrAttachmentForbidden = errors.New("attachment access forbidden")
)

// AttachmentBlobStore abstracts binary object storage (fulfilled by media.BlobStore).
type AttachmentBlobStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// Attachment represents a private file attached directly to one content-type record field.
// StorageKey is intentionally omitted from JSON responses.
type Attachment struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id,omitempty"`
	ContentType string `json:"content_type"`
	RecordID    string `json:"record_id"`
	FieldID     string `json:"field_id"`
	StorageKey  string `json:"-"`
	Filename    string `json:"filename"`
	MimeType    string `json:"mime_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Visibility  string `json:"visibility"`
	CreatedBy   string `json:"created_by,omitempty"`
	CreatedAt   string `json:"created_at"`
}

// AttachmentStore persists record attachment metadata with fail-closed tenant/RLS scoping.
type AttachmentStore struct {
	DB                 *sql.DB
	Dialect            database.Dialect
	RequireTenantScope bool
}

func (s AttachmentStore) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s AttachmentStore) scope(ctx context.Context) (string, error) {
	if !s.RequireTenantScope {
		return "", nil
	}
	sc, err := tenant.Require(ctx)
	if err != nil {
		return "", err
	}
	return sc.TenantID, nil
}

func newAttachmentID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "att_" + hex.EncodeToString(b[:])
}

func (s AttachmentStore) Create(ctx context.Context, att Attachment) (Attachment, error) {
	if s.DB == nil {
		return Attachment{}, database.ErrDatabaseRequired
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return Attachment{}, err
	}
	att.TenantID = tid
	if att.ID == "" {
		att.ID = newAttachmentID()
	}
	if att.Visibility == "" {
		att.Visibility = "private"
	}
	if att.CreatedAt == "" {
		att.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		q := fmt.Sprintf(`INSERT INTO content_attachments
			(id, tenant_id, content_type, record_id, field_id, storage_key, filename, mime_type, size_bytes, visibility, created_by, created_at)
			VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			s.p(1), s.p(2), s.p(3), s.p(4), s.p(5), s.p(6), s.p(7), s.p(8), s.p(9), s.p(10), s.p(11), s.p(12))
		_, execErr := tx.ExecContext(ctx, q, att.ID, att.TenantID, att.ContentType, att.RecordID, att.FieldID, att.StorageKey, att.Filename, att.MimeType, att.SizeBytes, att.Visibility, att.CreatedBy, att.CreatedAt)
		return execErr
	})
	if err != nil {
		return Attachment{}, err
	}
	return att, nil
}

func (s AttachmentStore) Get(ctx context.Context, contentType, recordID, attID string) (Attachment, error) {
	if s.DB == nil {
		return Attachment{}, database.ErrDatabaseRequired
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return Attachment{}, err
	}
	var out Attachment
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, func(qe database.QueryExecutor) error {
		q := fmt.Sprintf(`SELECT id, tenant_id, content_type, record_id, field_id, storage_key, filename, mime_type, size_bytes, visibility, created_by, created_at
			FROM content_attachments
			WHERE tenant_id = %s AND content_type = %s AND record_id = %s AND id = %s`,
			s.p(1), s.p(2), s.p(3), s.p(4))
		var createdAt string
		var createdRaw any
		scanErr := qe.QueryRowContext(ctx, q, tid, contentType, recordID, attID).Scan(
			&out.ID, &out.TenantID, &out.ContentType, &out.RecordID, &out.FieldID,
			&out.StorageKey, &out.Filename, &out.MimeType, &out.SizeBytes,
			&out.Visibility, &out.CreatedBy, &createdRaw,
		)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrAttachmentNotFound
		}
		if scanErr != nil {
			return scanErr
		}
		switch v := createdRaw.(type) {
		case time.Time:
			createdAt = v.UTC().Format(time.RFC3339)
		case string:
			createdAt = v
		case []byte:
			createdAt = string(v)
		}
		out.CreatedAt = strings.TrimSpace(createdAt)
		return nil
	})
	return out, err
}

func (s AttachmentStore) ListByRecord(ctx context.Context, contentType, recordID string) ([]Attachment, error) {
	if s.DB == nil {
		return nil, database.ErrDatabaseRequired
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	var items []Attachment
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, func(qe database.QueryExecutor) error {
		q := fmt.Sprintf(`SELECT id, tenant_id, content_type, record_id, field_id, storage_key, filename, mime_type, size_bytes, visibility, created_by, created_at
			FROM content_attachments
			WHERE tenant_id = %s AND content_type = %s AND record_id = %s
			ORDER BY created_at DESC`,
			s.p(1), s.p(2), s.p(3))
		rows, qErr := qe.QueryContext(ctx, q, tid, contentType, recordID)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			var item Attachment
			var createdRaw any
			if scanErr := rows.Scan(
				&item.ID, &item.TenantID, &item.ContentType, &item.RecordID, &item.FieldID,
				&item.StorageKey, &item.Filename, &item.MimeType, &item.SizeBytes,
				&item.Visibility, &item.CreatedBy, &createdRaw,
			); scanErr != nil {
				return scanErr
			}
			switch v := createdRaw.(type) {
			case time.Time:
				item.CreatedAt = v.UTC().Format(time.RFC3339)
			case string:
				item.CreatedAt = v
			case []byte:
				item.CreatedAt = string(v)
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	if items == nil {
		items = []Attachment{}
	}
	return items, err
}

func (s AttachmentStore) Delete(ctx context.Context, contentType, recordID, attID string) (Attachment, error) {
	existing, err := s.Get(ctx, contentType, recordID, attID)
	if err != nil {
		return Attachment{}, err
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return Attachment{}, err
	}
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		q := fmt.Sprintf(`DELETE FROM content_attachments WHERE tenant_id = %s AND content_type = %s AND record_id = %s AND id = %s`,
			s.p(1), s.p(2), s.p(3), s.p(4))
		res, execErr := tx.ExecContext(ctx, q, tid, contentType, recordID, attID)
		if execErr != nil {
			return execErr
		}
		if n, nErr := res.RowsAffected(); nErr == nil && n == 0 {
			return ErrAttachmentNotFound
		}
		return nil
	})
	if err != nil {
		return Attachment{}, err
	}
	return existing, nil
}
