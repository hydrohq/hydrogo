package contenttypes

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const maxInboundSnippetRunes = 500

var ErrInvalidInboundComm = errors.New("invalid inbound communication")

type InboundCommRequest struct {
	Channel      string `json:"channel,omitempty"`
	From         string `json:"from"`
	Subject      string `json:"subject,omitempty"`
	Body         string `json:"body"`
	MessageID    string `json:"message_id,omitempty"`
	ReceivedAt   string `json:"received_at,omitempty"`
	CollectionID string `json:"collection_id,omitempty"`
	RecordID     string `json:"record_id,omitempty"`
}

type InboundCommMatch struct {
	ID           string `json:"id"`
	CollectionID string `json:"collection_id"`
	RecordID     string `json:"record_id"`
	Duplicate    bool   `json:"duplicate,omitempty"`
}

type InboundCommStore struct {
	DB                 *sql.DB
	Dialect            database.Dialect
	RequireTenantScope bool
}

func (s InboundCommStore) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s InboundCommStore) scope(ctx context.Context) (string, error) {
	if !s.RequireTenantScope {
		return "", nil
	}
	sc, err := tenant.Require(ctx)
	if err != nil {
		return "", err
	}
	return sc.TenantID, nil
}

func newInboundCommID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "ic_" + hex.EncodeToString(b[:])
}

func maskSender(raw, channel string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "***"
	}
	if local, domain, ok := strings.Cut(trimmed, "@"); ok {
		if len(local) <= 1 {
			return "*@" + domain
		}
		return local[:1] + "***@" + domain
	}
	if channel == "sms" || channel == "whatsapp" {
		if len(trimmed) > 4 {
			return "***" + trimmed[len(trimmed)-4:]
		}
	}
	if len(trimmed) <= 2 {
		return "***"
	}
	return trimmed[:2] + "***"
}

func truncateSnippet(body string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", " "), "\n", " "))
	if utf8.RuneCountInString(clean) <= maxInboundSnippetRunes {
		return clean
	}
	runes := []rune(clean)
	return string(runes[:maxInboundSnippetRunes-1]) + "…"
}

func normalizePhoneDigits(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] >= '0' && raw[i] <= '9' {
			b.WriteByte(raw[i])
		}
	}
	return b.String()
}

func (s InboundCommStore) Ingest(ctx context.Context, service collections.Service, definitions []Definition, req InboundCommRequest) ([]InboundCommMatch, error) {
	if s.DB == nil {
		return nil, database.ErrDatabaseRequired
	}
	req.Channel = strings.TrimSpace(strings.ToLower(req.Channel))
	if req.Channel == "" {
		req.Channel = "email"
	}
	req.From = strings.TrimSpace(req.From)
	if strings.Contains(req.From, "<") {
		if parsed, err := mail.ParseAddress(req.From); err == nil && strings.TrimSpace(parsed.Address) != "" {
			req.From = strings.TrimSpace(parsed.Address)
		}
	}
	req.Subject = strings.TrimSpace(req.Subject)
	req.MessageID = strings.TrimSpace(req.MessageID)
	req.CollectionID = strings.TrimSpace(req.CollectionID)
	req.RecordID = strings.TrimSpace(req.RecordID)
	if req.From == "" || strings.TrimSpace(req.Body) == "" || len(req.From) > 255 || len(req.Subject) > 255 || len(req.MessageID) > 255 {
		return nil, ErrInvalidInboundComm
	}

	receivedAt := time.Now().UTC()
	if req.ReceivedAt != "" {
		if parsed, err := time.Parse(time.RFC3339, req.ReceivedAt); err == nil {
			receivedAt = parsed.UTC()
		}
	}

	type targetRef struct{ collectionID, recordID string }
	targets := make([]targetRef, 0)
	if req.CollectionID != "" && req.RecordID != "" {
		if _, err := service.GetRecord(ctx, req.CollectionID, req.RecordID); err != nil {
			return nil, collections.ErrRecordNotFound
		}
		targets = append(targets, targetRef{req.CollectionID, req.RecordID})
	} else {
		senderLower := strings.ToLower(req.From)
		senderDigits := normalizePhoneDigits(req.From)
		isPhone := req.Channel == "sms" || req.Channel == "whatsapp"
		for _, def := range definitions {
			var matchFields []Field
			for _, f := range def.Fields {
				if isPhone && (f.Format == collections.FormatPhone || f.ID == "phone") {
					matchFields = append(matchFields, f)
				} else if !isPhone && (f.Format == collections.FormatEmail || f.ID == "email") {
					matchFields = append(matchFields, f)
				}
			}
			if len(matchFields) == 0 {
				continue
			}
			for _, f := range matchFields {
				recs, err := service.QueryRecords(ctx, def.ID, collections.Query{
					Limit: 10,
					Where: []collections.Condition{{Field: f.ID, Op: collections.Equals, Value: req.From}},
				})
				if err != nil {
					continue
				}
				if len(recs) == 0 && !isPhone && senderLower != req.From {
					recs, _ = service.QueryRecords(ctx, def.ID, collections.Query{
						Limit: 10,
						Where: []collections.Condition{{Field: f.ID, Op: collections.Equals, Value: senderLower}},
					})
				}
				for _, rec := range recs {
					targets = append(targets, targetRef{def.ID, rec.ID})
				}
				if len(recs) == 0 && isPhone && len(senderDigits) >= 6 {
					// Small fallback scan only for phone formatting variants (spaces/dashes).
					all, _ := service.QueryRecords(ctx, def.ID, collections.Query{Limit: 100})
					for _, rec := range all {
						if val, ok := rec.Data[f.ID].(string); ok && normalizePhoneDigits(val) == senderDigits {
							targets = append(targets, targetRef{def.ID, rec.ID})
						}
					}
				}
			}
		}
	}

	seen := map[targetRef]bool{}
	deduped := make([]targetRef, 0, len(targets))
	for _, tgt := range targets {
		if !seen[tgt] {
			seen[tgt] = true
			deduped = append(deduped, tgt)
		}
	}
	if len(deduped) == 0 {
		return []InboundCommMatch{}, nil
	}

	tid, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	masked := maskSender(req.From, req.Channel)
	snippet := truncateSnippet(req.Body)
	now := time.Now().UTC()
	var recvArg, nowArg any = receivedAt.Format(time.RFC3339), now.Format(time.RFC3339)
	if s.Dialect == database.Postgres {
		recvArg, nowArg = receivedAt, now
	}

	matches := make([]InboundCommMatch, 0, len(deduped))
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		for _, tgt := range deduped {
			if req.MessageID != "" {
				var existingID string
				dupQ := fmt.Sprintf(`SELECT id FROM inbound_communications WHERE tenant_id = %s AND collection_id = %s AND record_id = %s AND message_id = %s LIMIT 1`,
					s.p(1), s.p(2), s.p(3), s.p(4))
				if err := tx.QueryRowContext(ctx, dupQ, tid, tgt.collectionID, tgt.recordID, req.MessageID).Scan(&existingID); err == nil {
					matches = append(matches, InboundCommMatch{ID: existingID, CollectionID: tgt.collectionID, RecordID: tgt.recordID, Duplicate: true})
					continue
				}
			}
			id := newInboundCommID()
			insQ := fmt.Sprintf(`INSERT INTO inbound_communications
				(id, tenant_id, collection_id, record_id, channel, sender_address, sender_masked, subject, snippet, message_id, received_at, created_at)
				VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)`,
				s.p(1), s.p(2), s.p(3), s.p(4), s.p(5), s.p(6), s.p(7), s.p(8), s.p(9), s.p(10), s.p(11), s.p(12))
			if _, err := tx.ExecContext(ctx, insQ, id, tid, tgt.collectionID, tgt.recordID, req.Channel, req.From, masked, req.Subject, snippet, req.MessageID, recvArg, nowArg); err != nil {
				return err
			}
			matches = append(matches, InboundCommMatch{ID: id, CollectionID: tgt.collectionID, RecordID: tgt.recordID})
		}
		return nil
	})
	return matches, err
}

func (s InboundCommStore) ListByRecord(ctx context.Context, collectionID, recordID string, limit int) ([]CommunicationEntry, int, error) {
	if s.DB == nil {
		return []CommunicationEntry{}, 0, nil
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return nil, 0, err
	}
	var out []CommunicationEntry
	var total int
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, func(qe database.QueryExecutor) error {
		countQ := fmt.Sprintf(`SELECT COUNT(*) FROM inbound_communications WHERE tenant_id = %s AND collection_id = %s AND record_id = %s`, s.p(1), s.p(2), s.p(3))
		if err := qe.QueryRowContext(ctx, countQ, tid, collectionID, recordID).Scan(&total); err != nil {
			return err
		}
		listQ := fmt.Sprintf(`SELECT id, channel, sender_masked, subject, snippet, received_at
			FROM inbound_communications
			WHERE tenant_id = %s AND collection_id = %s AND record_id = %s
			ORDER BY received_at DESC LIMIT %s`, s.p(1), s.p(2), s.p(3), s.p(4))
		rows, err := qe.QueryContext(ctx, listQ, tid, collectionID, recordID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]CommunicationEntry, 0)
		for rows.Next() {
			var e CommunicationEntry
			var recvRaw any
			if err := rows.Scan(&e.ID, &e.Channel, &e.RecipientMasked, &e.Subject, &e.Snippet, &recvRaw); err != nil {
				return err
			}
			e.Direction = "inbound"
			e.Status = "received"
			e.Timestamp = scanSavedViewTimestamp(recvRaw)
			e.CanRetry = false
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, total, err
}
