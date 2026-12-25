package contenttypes

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const (
	MaxNoteBodyChars = 10000
	MaxNoteMentions  = 20
	MaxNotesLimit    = 100
)

var (
	ErrNoteNotFound = errors.New("record note not found")
	ErrNoteInvalid  = errors.New("invalid record note")
	mentionPattern  = regexp.MustCompile(`(?:^|[\s(])@([A-Za-z0-9][A-Za-z0-9._-]{1,63}(?:@[A-Za-z0-9.-]+\.[A-Za-z]{2,})?)`)
)

// NoteAttachmentRef links a private record attachment to a note entry.
type NoteAttachmentRef struct {
	ID       string `json:"id"`
	Filename string `json:"filename,omitempty"`
}

// RecordNote is an internal comment, pinned note, or follow-up task attached to
// a collection record.
type RecordNote struct {
	ID           string              `json:"id"`
	TenantID     string              `json:"-"`
	CollectionID string              `json:"collection_id"`
	RecordID     string              `json:"record_id"`
	AuthorActor  string              `json:"author_actor"`
	Body         string              `json:"body"`
	Attachments  []NoteAttachmentRef `json:"attachments,omitempty"`
	Mentions     []string            `json:"mentions,omitempty"`
	Pinned       bool                `json:"pinned"`
	AssigneeID   string              `json:"assignee_id,omitempty"`
	DueAt        string              `json:"due_at,omitempty"`
	CompletedAt  string              `json:"completed_at,omitempty"`
	CreatedAt    string              `json:"created_at"`
	UpdatedAt    string              `json:"updated_at"`
}

// NoteEventEmitter publishes structured note events (`content.note_added`,
// `content.note_assigned`) to the outbox or workflow engine.
type NoteEventEmitter interface {
	EmitNoteEvent(ctx context.Context, topic, aggregateID string, payload map[string]any) error
}

// NoteStore persists tenant-scoped internal notes across SQLite, PostgreSQL
// (FORCE RLS), and MySQL.
type NoteStore struct {
	DB                 *sql.DB
	Dialect            database.Dialect
	RequireTenantScope bool
}

func (s NoteStore) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s NoteStore) boolArg(v bool) any {
	if s.Dialect == database.Postgres {
		return v
	}
	if v {
		return 1
	}
	return 0
}

func (s NoteStore) scope(ctx context.Context) (string, error) {
	if !s.RequireTenantScope {
		return "", nil
	}
	sc, err := tenant.Require(ctx)
	if err != nil {
		return "", err
	}
	return sc.TenantID, nil
}

func newNoteID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "note_" + hex.EncodeToString(b[:])
}

// extractMentions parses bounded, deduplicated @handle and @email tokens from plain text.
func extractMentions(body string) []string {
	matches := mentionPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		handle := strings.ToLower(strings.TrimRight(m[1], ".,;:!?)"))
		if handle == "" || seen[handle] {
			continue
		}
		seen[handle] = true
		out = append(out, handle)
		if len(out) >= MaxNoteMentions {
			break
		}
	}
	return out
}

func scanNoteRow(scan func(dest ...any) error) (RecordNote, error) {
	var n RecordNote
	var attJSON, menJSON string
	var rawPinned, rawCreated, rawUpdated any
	var rawDue, rawCompleted sql.NullString
	err := scan(
		&n.ID,
		&n.TenantID,
		&n.CollectionID,
		&n.RecordID,
		&n.AuthorActor,
		&n.Body,
		&attJSON,
		&menJSON,
		&rawPinned,
		&n.AssigneeID,
		&rawDue,
		&rawCompleted,
		&rawCreated,
		&rawUpdated,
	)
	if err != nil {
		return RecordNote{}, err
	}
	n.Pinned = scanSavedViewBool(rawPinned)
	n.CreatedAt = scanSavedViewTimestamp(rawCreated)
	n.UpdatedAt = scanSavedViewTimestamp(rawUpdated)
	if rawDue.Valid {
		n.DueAt = strings.TrimSpace(rawDue.String)
	}
	if rawCompleted.Valid {
		n.CompletedAt = strings.TrimSpace(rawCompleted.String)
	}
	if strings.TrimSpace(attJSON) != "" {
		_ = json.Unmarshal([]byte(attJSON), &n.Attachments)
	}
	if strings.TrimSpace(menJSON) != "" {
		_ = json.Unmarshal([]byte(menJSON), &n.Mentions)
	}
	return n, nil
}

const noteColumns = `id, tenant_id, collection_id, record_id, author_actor, body, attachments_json, mentions_json, pinned, assignee_id, due_at, completed_at, created_at, updated_at`

func (s NoteStore) List(ctx context.Context, collectionID, recordID string, limit, offset int) ([]RecordNote, int, error) {
	tenantID, err := s.scope(ctx)
	if err != nil {
		return nil, 0, err
	}
	if limit < 1 {
		limit = 50
	}
	if limit > MaxNotesLimit {
		limit = MaxNotesLimit
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	var notes []RecordNote
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, func(q database.QueryExecutor) error {
		countSQL := fmt.Sprintf(`SELECT COUNT(*) FROM record_notes WHERE tenant_id = %s AND collection_id = %s AND record_id = %s`, s.p(1), s.p(2), s.p(3))
		if qErr := q.QueryRowContext(ctx, countSQL, tenantID, collectionID, recordID).Scan(&total); qErr != nil {
			return qErr
		}
		listSQL := fmt.Sprintf(`SELECT %s FROM record_notes WHERE tenant_id = %s AND collection_id = %s AND record_id = %s ORDER BY pinned DESC, created_at DESC LIMIT %s OFFSET %s`, noteColumns, s.p(1), s.p(2), s.p(3), s.p(4), s.p(5))
		rows, qErr := q.QueryContext(ctx, listSQL, tenantID, collectionID, recordID, limit, offset)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			note, sErr := scanNoteRow(rows.Scan)
			if sErr != nil {
				return sErr
			}
			notes = append(notes, note)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, 0, err
	}
	if notes == nil {
		notes = []RecordNote{}
	}
	return notes, total, nil
}

func (s NoteStore) ListAssigned(ctx context.Context, assignees []string, includeCompleted bool, limit int) ([]RecordNote, error) {
	tenantID, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(assignees))
	norm := make([]string, 0, len(assignees))
	for _, a := range assignees {
		v := strings.ToLower(strings.TrimSpace(a))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		norm = append(norm, v)
	}
	if len(norm) == 0 {
		return []RecordNote{}, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > MaxNotesLimit {
		limit = MaxNotesLimit
	}

	args := []any{tenantID}
	clauses := []string{fmt.Sprintf("tenant_id = %s", s.p(len(args)))}
	placeholders := make([]string, 0, len(norm))
	for _, a := range norm {
		args = append(args, a)
		placeholders = append(placeholders, s.p(len(args)))
	}
	clauses = append(clauses, fmt.Sprintf("LOWER(assignee_id) IN (%s)", strings.Join(placeholders, ", ")))
	if !includeCompleted {
		clauses = append(clauses, "(completed_at IS NULL OR completed_at = '')")
	}
	args = append(args, limit)
	limitPlaceholder := s.p(len(args))

	var notes []RecordNote
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, func(q database.QueryExecutor) error {
		query := fmt.Sprintf(
			`SELECT %s FROM record_notes WHERE %s ORDER BY CASE WHEN completed_at IS NULL OR completed_at = '' THEN 0 ELSE 1 END ASC, CASE WHEN due_at IS NULL OR due_at = '' THEN 1 ELSE 0 END ASC, due_at ASC, created_at DESC LIMIT %s`,
			noteColumns,
			strings.Join(clauses, " AND "),
			limitPlaceholder,
		)
		rows, qErr := q.QueryContext(ctx, query, args...)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			note, sErr := scanNoteRow(rows.Scan)
			if sErr != nil {
				return sErr
			}
			notes = append(notes, note)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	if notes == nil {
		notes = []RecordNote{}
	}
	return notes, nil
}

func (s NoteStore) Get(ctx context.Context, collectionID, recordID, noteID string) (RecordNote, error) {
	tenantID, err := s.scope(ctx)
	if err != nil {
		return RecordNote{}, err
	}
	var note RecordNote
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(q database.Executor) error {
		query := fmt.Sprintf(`SELECT %s FROM record_notes WHERE tenant_id = %s AND collection_id = %s AND record_id = %s AND id = %s`, noteColumns, s.p(1), s.p(2), s.p(3), s.p(4))
		n, sErr := scanNoteRow(q.QueryRowContext(ctx, query, tenantID, collectionID, recordID, noteID).Scan)
		if errors.Is(sErr, sql.ErrNoRows) {
			return ErrNoteNotFound
		}
		if sErr != nil {
			return sErr
		}
		note = n
		return nil
	})
	return note, err
}

func (s NoteStore) Create(ctx context.Context, note RecordNote) (RecordNote, error) {
	tenantID, err := s.scope(ctx)
	if err != nil {
		return RecordNote{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	note.ID = newNoteID()
	note.TenantID = tenantID
	note.CreatedAt = now
	note.UpdatedAt = now
	attBytes, _ := json.Marshal(nonNilAttachments(note.Attachments))
	menBytes, _ := json.Marshal(nonNilStrings(note.Mentions))
	var dueVal any
	if note.DueAt != "" {
		dueVal = note.DueAt
	}
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		insertSQL := fmt.Sprintf(`INSERT INTO record_notes (id, tenant_id, collection_id, record_id, author_actor, body, attachments_json, mentions_json, pinned, assignee_id, due_at, completed_at, created_at, updated_at) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, NULL, %s, %s)`,
			s.p(1), s.p(2), s.p(3), s.p(4), s.p(5), s.p(6), s.p(7), s.p(8), s.p(9), s.p(10), s.p(11), s.p(12), s.p(13))
		_, eErr := tx.ExecContext(ctx, insertSQL,
			note.ID, note.TenantID, note.CollectionID, note.RecordID, note.AuthorActor, note.Body,
			string(attBytes), string(menBytes), s.boolArg(note.Pinned), note.AssigneeID, dueVal, note.CreatedAt, note.UpdatedAt,
		)
		return eErr
	})
	return note, err
}

func (s NoteStore) Update(ctx context.Context, note RecordNote) (RecordNote, error) {
	tenantID, err := s.scope(ctx)
	if err != nil {
		return RecordNote{}, err
	}
	note.TenantID = tenantID
	note.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	menBytes, _ := json.Marshal(nonNilStrings(note.Mentions))
	var dueVal, completedVal any
	if note.DueAt != "" {
		dueVal = note.DueAt
	}
	if note.CompletedAt != "" {
		completedVal = note.CompletedAt
	}
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		updateSQL := fmt.Sprintf(`UPDATE record_notes SET body = %s, mentions_json = %s, pinned = %s, assignee_id = %s, due_at = %s, completed_at = %s, updated_at = %s WHERE tenant_id = %s AND collection_id = %s AND record_id = %s AND id = %s`,
			s.p(1), s.p(2), s.p(3), s.p(4), s.p(5), s.p(6), s.p(7), s.p(8), s.p(9), s.p(10), s.p(11))
		res, eErr := tx.ExecContext(ctx, updateSQL,
			note.Body, string(menBytes), s.boolArg(note.Pinned), note.AssigneeID, dueVal, completedVal, note.UpdatedAt,
			tenantID, note.CollectionID, note.RecordID, note.ID,
		)
		if eErr != nil {
			return eErr
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return ErrNoteNotFound
		}
		return nil
	})
	return note, err
}

func (s NoteStore) Delete(ctx context.Context, collectionID, recordID, noteID string) error {
	tenantID, err := s.scope(ctx)
	if err != nil {
		return err
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		delSQL := fmt.Sprintf(`DELETE FROM record_notes WHERE tenant_id = %s AND collection_id = %s AND record_id = %s AND id = %s`, s.p(1), s.p(2), s.p(3), s.p(4))
		res, eErr := tx.ExecContext(ctx, delSQL, tenantID, collectionID, recordID, noteID)
		if eErr != nil {
			return eErr
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return ErrNoteNotFound
		}
		return nil
	})
}

func nonNilAttachments(in []NoteAttachmentRef) []NoteAttachmentRef {
	if in == nil {
		return []NoteAttachmentRef{}
	}
	return in
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
