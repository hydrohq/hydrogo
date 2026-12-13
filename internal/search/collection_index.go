package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/hydrohq/hydrogo/internal/canonical"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const (
	// DefaultCollectionSearchLimit bounds public collection search hits per page.
	DefaultCollectionSearchLimit = 20
	maxSearchBodyBytes           = 64 << 10
	maxSearchTitleRunes          = 240
)

// IndexDocument is one flattened, tenant-scoped searchable record projection.
type IndexDocument struct {
	TenantID     string    `json:"tenant_id"`
	CollectionID string    `json:"collection_id"`
	RecordID     string    `json:"record_id"`
	Locale       string    `json:"locale"`
	Status       string    `json:"status"`
	Title        string    `json:"title"`
	Body         string    `json:"body"`
	WeightTitle  int       `json:"weight_title"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// DocumentID returns a composite unique key suitable for external search engines.
func (d IndexDocument) DocumentID() string {
	return fmt.Sprintf("%s__%s__%s__%s", safeDocPart(d.TenantID), safeDocPart(d.CollectionID), safeDocPart(d.RecordID), safeDocPart(d.Locale))
}

func safeDocPart(v string) string {
	if v == "" {
		return "default"
	}
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, v)
}

// CollectionQuery filters a tenant-scoped search across one or more collections.
type CollectionQuery struct {
	TenantID      string
	CollectionIDs []string
	Text          string
	Locale        string
	IncludeDrafts bool
	Limit         int
	Offset        int
	Synonyms      []SynonymRule
}

// SynonymSyncer is optionally implemented by search engines that maintain a
// server-side synonym dictionary (such as Meilisearch).
type SynonymSyncer interface {
	SyncSynonyms(ctx context.Context, rules []SynonymRule) error
}

// CollectionHit is one matching collection record hit with relevance score and snippet.
type CollectionHit struct {
	CollectionID string    `json:"collection_id"`
	RecordID     string    `json:"record_id"`
	Locale       string    `json:"locale,omitempty"`
	Status       string    `json:"status"`
	Score        float64   `json:"score"`
	Title        string    `json:"title"`
	Snippet      string    `json:"snippet,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CollectionResponse wraps paginated collection search results.
type CollectionResponse struct {
	Items []CollectionHit `json:"items"`
	Total int             `json:"total"`
}

// IndexDriver abstracts indexing and querying declarative collection documents.
type IndexDriver interface {
	Upsert(ctx context.Context, docs ...IndexDocument) error
	Delete(ctx context.Context, tenantID, collectionID, recordID string) error
	Search(ctx context.Context, q CollectionQuery) (CollectionResponse, error)
	ResetCollection(ctx context.Context, tenantID, collectionID string) error
}

// HasSearchableFields reports whether def declares at least one searchable field.
func HasSearchableFields(def contenttypes.Definition) bool {
	for _, f := range def.Fields {
		if f.Searchable {
			return true
		}
	}
	return false
}

// BuildDocument flattens a collection record according to def's searchable fields.
// Returns (doc, false) when the collection has no searchable fields or no extractable text.
func BuildDocument(def contenttypes.Definition, tenantID string, rec collections.Record, locale string) (IndexDocument, bool) {
	if !HasSearchableFields(def) {
		return IndexDocument{}, false
	}

	status := "published"
	if def.Drafts {
		status = "draft"
		if raw, ok := rec.Data[contenttypes.StatusField].(string); ok {
			if trimmed := strings.ToLower(strings.TrimSpace(raw)); trimmed != "" {
				status = trimmed
			}
		}
	}

	var title string
	weightTitle := 1
	bodyParts := make([]string, 0, len(def.Fields))

	for _, f := range def.Fields {
		if !f.Searchable {
			continue
		}
		rawVal, ok := rec.Data[f.ID]
		if !ok || rawVal == nil {
			continue
		}
		textVal := strings.TrimSpace(extractFieldText(f.Kind, rawVal))
		if textVal == "" {
			continue
		}
		w := clampSearchWeight(f.SearchWeight)
		if f.ID == def.TitleField && title == "" {
			title = truncateRunes(textVal, maxSearchTitleRunes)
			weightTitle = w
		}
		bodyParts = append(bodyParts, textVal)
		// Only record an elevated weight for non-title high-priority searchable fields
		// if no title field set a higher boost.
		if title == "" && w > weightTitle {
			weightTitle = w
		}
	}

	if title == "" && len(bodyParts) > 0 {
		title = truncateRunes(bodyParts[0], maxSearchTitleRunes)
	}

	body := strings.Join(bodyParts, " ")
	if title == "" && body == "" {
		return IndexDocument{}, false
	}
	if len(body) > maxSearchBodyBytes {
		body = truncateUTF8(body, maxSearchBodyBytes)
	}

	updated := rec.UpdatedAt
	if updated.IsZero() {
		updated = rec.CreatedAt
	}
	if updated.IsZero() {
		updated = time.Now().UTC()
	}

	return IndexDocument{
		TenantID:     tenantID,
		CollectionID: def.ID,
		RecordID:     rec.ID,
		Locale:       canonical.Locale(locale),
		Status:       status,
		Title:        title,
		Body:         body,
		WeightTitle:  weightTitle,
		UpdatedAt:    updated.UTC(),
	}, true
}

func clampSearchWeight(w int) int {
	if w <= 0 {
		return 1
	}
	if w > 10 {
		return 10
	}
	return w
}

func extractFieldText(kind string, val any) string {
	raw := strings.TrimSpace(fmt.Sprint(val))
	if raw == "" || raw == "<nil>" {
		return ""
	}
	if kind == "richtext" {
		return stripHTMLText(raw)
	}
	return strings.Join(strings.Fields(raw), " ")
}

func stripHTMLText(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	inTag := false
	for _, r := range input {
		switch {
		case r == '<':
			inTag = true
			b.WriteByte(' ')
		case r == '>':
			inTag = false
			b.WriteByte(' ')
		case !inTag:
			b.WriteRune(r)
		}
	}
	unescaped := html.UnescapeString(b.String())
	return strings.Join(strings.Fields(unescaped), " ")
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimSpace(string(runes[:max]))
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && (s[maxBytes]&0xC0) == 0x80 {
		maxBytes--
	}
	return s[:maxBytes]
}

// SQLIndexDriver stores and queries collection search documents in SQLite (FTS5),
// PostgreSQL (tsvector + GIN + RLS), or MySQL (FULLTEXT).
type SQLIndexDriver struct {
	DB                 database.QueryExecutor
	Dialect            database.Dialect
	RequireTenantScope bool
	Synonyms           []SynonymRule
}

func (d SQLIndexDriver) withinQuery(ctx context.Context, tenantID string, fn func(database.QueryExecutor) error) error {
	if err := database.RequireExecutor(d.DB); err != nil {
		return err
	}
	scopedCtx := ctx
	if scopedCtx == nil {
		scopedCtx = context.Background()
	}
	if _, err := tenant.FromContext(scopedCtx); err != nil && strings.TrimSpace(tenantID) != "" {
		if scope, sErr := tenant.NewScope(tenantID, tenantID); sErr == nil {
			scopedCtx = tenant.WithScope(scopedCtx, scope)
		}
	}
	if dbHandle, ok := d.DB.(database.DB); ok {
		return database.NewTenantTransactor(dbHandle, d.Dialect, d.RequireTenantScope).WithinQuery(scopedCtx, fn)
	}
	return fn(d.DB)
}

func (d SQLIndexDriver) Upsert(ctx context.Context, docs ...IndexDocument) error {
	if len(docs) == 0 {
		return nil
	}
	if err := database.RequireExecutor(d.DB); err != nil {
		return err
	}
	for _, doc := range docs {
		if strings.TrimSpace(doc.CollectionID) == "" || strings.TrimSpace(doc.RecordID) == "" {
			continue
		}
		updated := doc.UpdatedAt
		if updated.IsZero() {
			updated = time.Now().UTC()
		}
		weight := clampSearchWeight(doc.WeightTitle)
		locale := canonical.Locale(doc.Locale)
		status := strings.TrimSpace(doc.Status)
		if status == "" {
			status = "published"
		}

		var query string
		var args []any
		switch d.Dialect {
		case database.SQLite:
			query = `INSERT INTO collection_search_documents
				(tenant_id, collection_id, record_id, locale, status, title, body, weight_title, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (tenant_id, collection_id, record_id, locale) DO UPDATE SET
					status = excluded.status,
					title = excluded.title,
					body = excluded.body,
					weight_title = excluded.weight_title,
					updated_at = excluded.updated_at`
			args = []any{doc.TenantID, doc.CollectionID, doc.RecordID, locale, status, doc.Title, doc.Body, weight, updated.UTC().Format(time.RFC3339Nano)}
		case database.Postgres:
			query = `INSERT INTO collection_search_documents
				(tenant_id, collection_id, record_id, locale, status, title, body, weight_title, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
				ON CONFLICT (tenant_id, collection_id, record_id, locale) DO UPDATE SET
					status = excluded.status,
					title = excluded.title,
					body = excluded.body,
					weight_title = excluded.weight_title,
					updated_at = excluded.updated_at`
			args = []any{doc.TenantID, doc.CollectionID, doc.RecordID, locale, status, doc.Title, doc.Body, weight, updated.UTC()}
		case database.MySQL:
			query = `INSERT INTO collection_search_documents
				(tenant_id, collection_id, record_id, locale, status, title, body, weight_title, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE
					status = VALUES(status),
					title = VALUES(title),
					body = VALUES(body),
					weight_title = VALUES(weight_title),
					updated_at = VALUES(updated_at)`
			args = []any{doc.TenantID, doc.CollectionID, doc.RecordID, locale, status, doc.Title, doc.Body, weight, updated.UTC()}
		default:
			return fmt.Errorf("unsupported search SQL dialect %q", d.Dialect)
		}

		if err := d.withinQuery(ctx, doc.TenantID, func(exec database.QueryExecutor) error {
			_, execErr := exec.ExecContext(ctx, query, args...)
			return execErr
		}); err != nil {
			return fmt.Errorf("upsert collection search doc %s/%s: %w", doc.CollectionID, doc.RecordID, err)
		}
	}
	return nil
}

func (d SQLIndexDriver) Delete(ctx context.Context, tenantID, collectionID, recordID string) error {
	query := fmt.Sprintf(
		`DELETE FROM collection_search_documents WHERE tenant_id = %s AND collection_id = %s AND record_id = %s`,
		sqlPlaceholder(d.Dialect, 1), sqlPlaceholder(d.Dialect, 2), sqlPlaceholder(d.Dialect, 3),
	)
	return d.withinQuery(ctx, tenantID, func(exec database.QueryExecutor) error {
		_, err := exec.ExecContext(ctx, query, tenantID, collectionID, recordID)
		return err
	})
}

func (d SQLIndexDriver) ResetCollection(ctx context.Context, tenantID, collectionID string) error {
	query := fmt.Sprintf(
		`DELETE FROM collection_search_documents WHERE tenant_id = %s AND collection_id = %s`,
		sqlPlaceholder(d.Dialect, 1), sqlPlaceholder(d.Dialect, 2),
	)
	return d.withinQuery(ctx, tenantID, func(exec database.QueryExecutor) error {
		_, err := exec.ExecContext(ctx, query, tenantID, collectionID)
		return err
	})
}

func (d SQLIndexDriver) Search(ctx context.Context, q CollectionQuery) (CollectionResponse, error) {
	if err := database.RequireExecutor(d.DB); err != nil {
		return CollectionResponse{}, err
	}
	text := strings.TrimSpace(q.Text)
	if text == "" || len(text) > MaxQueryLength {
		return CollectionResponse{}, errors.New("search query must contain between 1 and 256 characters")
	}
	if len(q.CollectionIDs) == 0 {
		return CollectionResponse{Items: []CollectionHit{}, Total: 0}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultCollectionSearchLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > MaxOffset {
		return CollectionResponse{}, errors.New("search offset exceeds limit")
	}
	locale := canonical.Locale(q.Locale)
	dict := CompileSynonymDictionary(MergeSynonymRules(d.Synonyms, q.Synonyms), locale)

	var resp CollectionResponse
	err := d.withinQuery(ctx, q.TenantID, func(exec database.QueryExecutor) error {
		var searchErr error
		switch d.Dialect {
		case database.SQLite:
			resp, searchErr = d.searchSQLite(ctx, exec, q, text, locale, dict, limit, offset)
		case database.Postgres:
			resp, searchErr = d.searchPostgres(ctx, exec, q, text, locale, dict, limit, offset)
		case database.MySQL:
			resp, searchErr = d.searchMySQL(ctx, exec, q, text, locale, dict, limit, offset)
		default:
			searchErr = fmt.Errorf("unsupported search SQL dialect %q", d.Dialect)
		}
		return searchErr
	})
	return resp, err
}

func (d SQLIndexDriver) searchSQLite(ctx context.Context, exec database.QueryExecutor, q CollectionQuery, text, locale string, dict SynonymDictionary, limit, offset int) (CollectionResponse, error) {
	ftsExpr := sqliteFTSQueryWithSynonyms(text, dict)
	if ftsExpr == "" {
		return CollectionResponse{Items: []CollectionHit{}, Total: 0}, nil
	}

	args := []any{ftsExpr, q.TenantID}
	colPlaceholders := make([]string, 0, len(q.CollectionIDs))
	for _, cid := range q.CollectionIDs {
		colPlaceholders = append(colPlaceholders, "?")
		args = append(args, cid)
	}

	where := []string{
		"collection_search_fts MATCH ?",
		"d.tenant_id = ?",
		fmt.Sprintf("d.collection_id IN (%s)", strings.Join(colPlaceholders, ",")),
	}
	if !q.IncludeDrafts {
		where = append(where, "d.status = 'published'")
	}
	if locale != "" {
		where = append(where, "d.locale = ?")
		args = append(args, locale)
	}
	whereClause := strings.Join(where, " AND ")

	countQuery := `SELECT COUNT(*) FROM collection_search_documents d JOIN collection_search_fts ON collection_search_fts.rowid = d.rowid WHERE ` + whereClause
	var total int
	if err := exec.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return CollectionResponse{}, err
	}
	if total == 0 {
		return CollectionResponse{Items: []CollectionHit{}, Total: 0}, nil
	}

	listQuery := `SELECT d.collection_id, d.record_id, d.locale, d.status, d.title, d.body, d.updated_at,
		(-bm25(collection_search_fts, 2.0, 1.0)) * (1.0 + CAST(d.weight_title AS REAL) * 0.1) AS rank_score
		FROM collection_search_documents d
		JOIN collection_search_fts ON collection_search_fts.rowid = d.rowid
		WHERE ` + whereClause + `
		ORDER BY rank_score DESC, d.updated_at DESC, d.record_id ASC
		LIMIT ? OFFSET ?`
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := exec.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return CollectionResponse{}, err
	}
	defer rows.Close()

	terms := tokenize(text)
	hits := make([]CollectionHit, 0, limit)
	for rows.Next() {
		var hit CollectionHit
		var body, updatedRaw string
		if err := rows.Scan(&hit.CollectionID, &hit.RecordID, &hit.Locale, &hit.Status, &hit.Title, &body, &updatedRaw, &hit.Score); err != nil {
			return CollectionResponse{}, err
		}
		hit.Snippet = snippet(body, terms)
		if parsed, err := time.Parse(time.RFC3339Nano, updatedRaw); err == nil {
			hit.UpdatedAt = parsed
		}
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return CollectionResponse{}, err
	}
	return CollectionResponse{Items: hits, Total: total}, nil
}

func (d SQLIndexDriver) searchPostgres(ctx context.Context, exec database.QueryExecutor, q CollectionQuery, text, locale string, dict SynonymDictionary, limit, offset int) (CollectionResponse, error) {
	pos := 1
	pText := fmt.Sprintf("$%d", pos)
	pos++
	pTenant := fmt.Sprintf("$%d", pos)
	pos++

	queryParam := text
	tsMatch := fmt.Sprintf("search_vector @@ websearch_to_tsquery('simple', %s)", pText)
	tsRank := fmt.Sprintf("(ts_rank_cd(search_vector, websearch_to_tsquery('simple', %s)) * (1.0 + weight_title * 0.1)) AS rank_score", pText)
	if tsExpr, expanded := postgresTSQueryWithSynonyms(text, dict); expanded {
		queryParam = tsExpr
		tsMatch = fmt.Sprintf("search_vector @@ to_tsquery('simple', %s)", pText)
		tsRank = fmt.Sprintf("(ts_rank_cd(search_vector, to_tsquery('simple', %s)) * (1.0 + weight_title * 0.1)) AS rank_score", pText)
	}

	args := []any{queryParam, q.TenantID}
	colPlaceholders := make([]string, 0, len(q.CollectionIDs))
	for _, cid := range q.CollectionIDs {
		colPlaceholders = append(colPlaceholders, fmt.Sprintf("$%d", pos))
		args = append(args, cid)
		pos++
	}

	where := []string{
		tsMatch,
		fmt.Sprintf("tenant_id = %s", pTenant),
		fmt.Sprintf("collection_id IN (%s)", strings.Join(colPlaceholders, ",")),
	}
	if !q.IncludeDrafts {
		where = append(where, "status = 'published'")
	}
	if locale != "" {
		where = append(where, fmt.Sprintf("locale = $%d", pos))
		args = append(args, locale)
		pos++
	}
	whereClause := strings.Join(where, " AND ")

	countQuery := `SELECT COUNT(*) FROM collection_search_documents WHERE ` + whereClause
	var total int
	if err := exec.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return CollectionResponse{}, err
	}
	if total == 0 {
		return CollectionResponse{Items: []CollectionHit{}, Total: 0}, nil
	}

	pLimit := fmt.Sprintf("$%d", pos)
	pos++
	pOffset := fmt.Sprintf("$%d", pos)
	listQuery := fmt.Sprintf(`SELECT collection_id, record_id, locale, status, title, body, updated_at,
		%s
		FROM collection_search_documents
		WHERE %s
		ORDER BY rank_score DESC, updated_at DESC, record_id ASC
		LIMIT %s OFFSET %s`, tsRank, whereClause, pLimit, pOffset)
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := exec.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return CollectionResponse{}, err
	}
	defer rows.Close()

	return scanTypedCollectionHits(rows, tokenize(text), total)
}

func (d SQLIndexDriver) searchMySQL(ctx context.Context, exec database.QueryExecutor, q CollectionQuery, text, locale string, dict SynonymDictionary, limit, offset int) (CollectionResponse, error) {
	queryText := text
	matchExpr := "MATCH(title, body) AGAINST (? IN NATURAL LANGUAGE MODE)"
	if boolExpr, expanded := mysqlFTSQueryWithSynonyms(text, dict); expanded {
		queryText = boolExpr
		matchExpr = "MATCH(title, body) AGAINST (? IN BOOLEAN MODE)"
	}

	args := []any{q.TenantID}
	colPlaceholders := make([]string, 0, len(q.CollectionIDs))
	for _, cid := range q.CollectionIDs {
		colPlaceholders = append(colPlaceholders, "?")
		args = append(args, cid)
	}
	where := []string{
		"tenant_id = ?",
		fmt.Sprintf("collection_id IN (%s)", strings.Join(colPlaceholders, ",")),
		matchExpr,
	}
	args = append(args, queryText)
	if !q.IncludeDrafts {
		where = append(where, "status = 'published'")
	}
	if locale != "" {
		where = append(where, "locale = ?")
		args = append(args, locale)
	}
	whereClause := strings.Join(where, " AND ")

	countQuery := `SELECT COUNT(*) FROM collection_search_documents WHERE ` + whereClause
	var total int
	if err := exec.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return CollectionResponse{}, err
	}
	if total == 0 {
		return CollectionResponse{Items: []CollectionHit{}, Total: 0}, nil
	}

	listQuery := `SELECT collection_id, record_id, locale, status, title, body, updated_at,
		(` + matchExpr + ` * (1.0 + weight_title * 0.1)) AS rank_score
		FROM collection_search_documents
		WHERE ` + whereClause + `
		ORDER BY rank_score DESC, updated_at DESC, record_id ASC
		LIMIT ? OFFSET ?`
	listArgs := make([]any, 0, len(args)+3)
	listArgs = append(listArgs, queryText)
	listArgs = append(listArgs, args...)
	listArgs = append(listArgs, limit, offset)
	rows, err := exec.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return CollectionResponse{}, err
	}
	defer rows.Close()

	return scanTypedCollectionHits(rows, tokenize(text), total)
}

func scanTypedCollectionHits(rows *sql.Rows, terms []string, total int) (CollectionResponse, error) {
	hits := make([]CollectionHit, 0)
	for rows.Next() {
		var hit CollectionHit
		var body string
		if err := rows.Scan(&hit.CollectionID, &hit.RecordID, &hit.Locale, &hit.Status, &hit.Title, &body, &hit.UpdatedAt, &hit.Score); err != nil {
			return CollectionResponse{}, err
		}
		hit.Snippet = snippet(body, terms)
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return CollectionResponse{}, err
	}
	sortCollectionHits(hits)
	return CollectionResponse{Items: hits, Total: total}, nil
}

func sortCollectionHits(hits []CollectionHit) {
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if !hits[i].UpdatedAt.Equal(hits[j].UpdatedAt) {
			return hits[i].UpdatedAt.After(hits[j].UpdatedAt)
		}
		return hits[i].RecordID < hits[j].RecordID
	})
}

// sqliteFTSQuery converts user text into safe FTS5 prefix/token terms so punctuation
// and FTS syntax characters never trigger SQLite operational errors.
func sqliteFTSQuery(input string) string {
	fields := strings.FieldsFunc(input, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(fields) == 0 {
		return ""
	}
	terms := make([]string, 0, len(fields))
	for _, token := range fields {
		cleaned := strings.ReplaceAll(token, `"`, "")
		if cleaned == "" {
			continue
		}
		// Quote tokens so FTS5 keywords like OR/AND/NOT remain literal search terms.
		terms = append(terms, `"`+cleaned+`"*`)
		if len(terms) >= 12 {
			break
		}
	}
	return strings.Join(terms, " AND ")
}
