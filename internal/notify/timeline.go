package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

// RecordCommunication is a redacted, read-only view of an outbound
// notification_outbox delivery correlated with a content-type record.
type RecordCommunication struct {
	ID              string `json:"id"`
	Channel         string `json:"channel"`
	Status          string `json:"status"` // "queued" | "sent" | "failed"
	RecipientMasked string `json:"recipient_masked"`
	Subject         string `json:"subject,omitempty"`
	TemplateKey     string `json:"template_key,omitempty"`
	Category        string `json:"category,omitempty"`
	Attempts        int    `json:"attempts"`
	LastError       string `json:"last_error,omitempty"`
	Timestamp       string `json:"timestamp"`
	CanRetry        bool   `json:"can_retry"`
}

var (
	secretBearerPattern = regexp.MustCompile(`(?i)\b(bearer|token|api[_-]?key|secret|password)\s*[:=]\s*[^\s,;]+`)
	secretURLPattern    = regexp.MustCompile(`https?://[^\s"'<>]+`)
)

func sanitizeRef(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 128 {
		return ""
	}
	return trimmed
}

// MaskRecipient redacts email addresses, phone numbers, and webhook URLs so
// timeline responses never expose full recipient PII or credentials.
func MaskRecipient(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "@") && !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		local, domain, ok := strings.Cut(trimmed, "@")
		if ok && domain != "" {
			if len(local) <= 2 {
				return "***@" + domain
			}
			return local[:2] + "***@" + domain
		}
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		if u, err := url.Parse(trimmed); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host + "/***"
		}
		return "https://***"
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, trimmed)
	if len(digits) >= 4 {
		return "***" + digits[len(digits)-4:]
	}
	if len(trimmed) <= 2 {
		return "***"
	}
	return trimmed[:1] + "***"
}

// SanitizeDeliveryError removes probable credentials/tokens/query-bearing URLs
// and truncates the error summary for safe display in Admin Studio.
func SanitizeDeliveryError(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	clean := secretBearerPattern.ReplaceAllString(trimmed, "$1=[REDACTED]")
	clean = secretURLPattern.ReplaceAllStringFunc(clean, func(match string) string {
		if u, err := url.Parse(match); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host + "/***"
		}
		return "[URL]"
	})
	if len([]rune(clean)) > 200 {
		clean = string([]rune(clean)[:200]) + "..."
	}
	return clean
}

// ListByRecord returns redacted outbound notifications linked to
// (collectionID, recordID) within the caller's tenant scope (RLS-safe).
func (s OutboxStore) ListByRecord(ctx context.Context, db *sql.DB, collectionID, recordID string, limit, offset int) ([]RecordCommunication, int, error) {
	if db == nil {
		return nil, 0, database.ErrDatabaseRequired
	}
	tid, err := s.tenantID(ctx)
	if err != nil {
		return nil, 0, err
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	var out []RecordCommunication
	err = database.NewTenantTransactor(db, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, func(qe database.QueryExecutor) error {
		countSQL := `SELECT COUNT(*) FROM notification_outbox WHERE tenant_id = ` + s.p(1) + ` AND collection_id = ` + s.p(2) + ` AND record_id = ` + s.p(3)
		if qErr := qe.QueryRowContext(ctx, countSQL, tid, collectionID, recordID).Scan(&total); qErr != nil {
			return qErr
		}
		listSQL := `SELECT id, channel, payload, attempts, next_attempt_at, sent_at, last_error
			FROM notification_outbox
			WHERE tenant_id = ` + s.p(1) + ` AND collection_id = ` + s.p(2) + ` AND record_id = ` + s.p(3) + `
			ORDER BY COALESCE(sent_at, next_attempt_at) DESC
			LIMIT ` + s.p(4) + ` OFFSET ` + s.p(5)
		rows, qErr := qe.QueryContext(ctx, listSQL, tid, collectionID, recordID, limit, offset)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			var id, channel, payload, lastErr string
			var attempts int
			var nextRaw, sentRaw any
			if scanErr := rows.Scan(&id, &channel, &payload, &attempts, &nextRaw, &sentRaw, &lastErr); scanErr != nil {
				return scanErr
			}
			var req NotificationRequest
			_ = json.Unmarshal([]byte(payload), &req)
			status := "queued"
			ts := ""
			if sentRaw != nil {
				if parsed, pErr := s.parseTime(sentRaw); pErr == nil {
					status = "sent"
					ts = parsed.UTC().Format(time.RFC3339)
				}
			}
			if status != "sent" {
				if strings.TrimSpace(lastErr) != "" {
					status = "failed"
				}
				if parsed, pErr := s.parseTime(nextRaw); pErr == nil {
					ts = parsed.UTC().Format(time.RFC3339)
				}
			}
			out = append(out, RecordCommunication{
				ID:              id,
				Channel:         channel,
				Status:          status,
				RecipientMasked: MaskRecipient(req.Recipient),
				Subject:         strings.TrimSpace(req.Subject),
				TemplateKey:     strings.TrimSpace(req.TemplateKey),
				Category:        strings.TrimSpace(req.Category),
				Attempts:        attempts,
				LastError:       SanitizeDeliveryError(lastErr),
				Timestamp:       ts,
				CanRetry:        status == "failed",
			})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, 0, err
	}
	if out == nil {
		out = []RecordCommunication{}
	}
	return out, total, nil
}

// RetryByRecord re-queues a failed outbound notification correlated with
// (collectionID, recordID) within the caller's tenant scope.
func (s OutboxStore) RetryByRecord(ctx context.Context, db *sql.DB, collectionID, recordID, id string) error {
	if db == nil {
		return database.ErrDatabaseRequired
	}
	tid, err := s.tenantID(ctx)
	if err != nil {
		return err
	}
	now := s.dbTime(time.Now().UTC())
	return database.NewTenantTransactor(db, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		updateSQL := `UPDATE notification_outbox SET attempts = 0, next_attempt_at = ` + s.p(1) + `, last_error = ''
			WHERE id = ` + s.p(2) + ` AND tenant_id = ` + s.p(3) + ` AND collection_id = ` + s.p(4) + ` AND record_id = ` + s.p(5) + `
			AND sent_at IS NULL AND last_error <> '' AND next_attempt_at <= ` + s.p(6) + ` AND LOWER(last_error) NOT LIKE '%consent denied%'`
		res, eErr := tx.ExecContext(ctx, updateSQL, now, id, tid, collectionID, recordID, now)
		if eErr != nil {
			return eErr
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return errors.New("communication not found or not retryable")
		}
		return nil
	})
}
