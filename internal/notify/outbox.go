package notify

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

// ErrLeaseLost means the row was reclaimed by another worker (its attempts
// token moved on) before this worker wrote back, so the write is ignored.
var ErrLeaseLost = errors.New("notify: notification lease lost")

type NotificationRecord struct {
	ID            string     `json:"id"`
	Channel       string     `json:"channel"`
	Payload       string     `json:"payload"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"next_attempt_at"`
	SentAt        *time.Time `json:"sent_at,omitempty"`
	LastError     string     `json:"last_error"`
	TenantID      string     `json:"tenant_id"`
}

type OutboxStore struct {
	Dialect            database.Dialect
	RequireTenantScope bool
	// ClaimLease is how long a claimed row stays invisible to other workers.
	// It bounds re-delivery after a crashed worker; zero means one minute.
	ClaimLease time.Duration
}

// claimLease returns the configured lease or the safe default.
func (s OutboxStore) claimLease() time.Duration {
	if s.ClaimLease <= 0 {
		return time.Minute
	}
	return s.ClaimLease
}

func (s OutboxStore) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s OutboxStore) dbTime(t time.Time) any {
	if s.Dialect == database.MySQL {
		return t.UTC()
	}
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

func (s OutboxStore) parseTime(value any) (time.Time, error) {
	switch v := value.(type) {
	case time.Time:
		return v.UTC(), nil
	case string:
		return time.Parse(time.RFC3339Nano, v)
	case []byte:
		return time.Parse(time.RFC3339Nano, string(v))
	default:
		return time.Time{}, fmt.Errorf("unsupported stored time type %T", value)
	}
}

func (s OutboxStore) tenantID(ctx context.Context) (string, error) {
	if !s.RequireTenantScope {
		return "", nil
	}
	scope, err := tenant.Require(ctx)
	if err != nil {
		return "", err
	}
	return scope.TenantID, nil
}

func generateOutboxID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "nob_" + hex.EncodeToString(b), nil
}

func (s OutboxStore) enqueue(ctx context.Context, db database.Executor, channel string, msg Message) error {
	payloadBytes, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal notification payload: %w", err)
	}
	return s.enqueueRaw(ctx, db, channel, string(payloadBytes))
}

func (s OutboxStore) enqueueNotification(ctx context.Context, db database.Executor, req NotificationRequest) error {
	ch, err := ParseChannel(string(req.Channel))
	if err != nil {
		return err
	}
	req.Channel = ch
	// The tenant is taken from the trusted request scope, never from the
	// caller-supplied payload, so a notification cannot be filed under another
	// tenant's outbox.
	if tid, err := s.tenantID(ctx); err != nil {
		return err
	} else if tid != "" {
		req.TenantID = tid
	}
	payloadBytes, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal notification request: %w", err)
	}
	collectionID := sanitizeRef(req.Metadata["collection"])
	if collectionID == "" {
		collectionID = sanitizeRef(req.Metadata["collection_id"])
	}
	recordID := sanitizeRef(req.Metadata["record_id"])
	return s.enqueueRawWithRef(ctx, db, string(ch), string(payloadBytes), collectionID, recordID)
}

func (s OutboxStore) enqueueRaw(ctx context.Context, db database.Executor, channel, payload string) error {
	return s.enqueueRawWithRef(ctx, db, channel, payload, "", "")
}

func (s OutboxStore) enqueueRawWithRef(ctx context.Context, db database.Executor, channel, payload, collectionID, recordID string) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	tid, err := s.tenantID(ctx)
	if err != nil {
		return err
	}
	id, err := generateOutboxID()
	if err != nil {
		return fmt.Errorf("generate notification id: %w", err)
	}
	now := time.Now().UTC()
	query := `INSERT INTO notification_outbox (id, channel, payload, attempts, next_attempt_at, last_error, tenant_id, collection_id, record_id) VALUES (` +
		s.p(1) + `, ` + s.p(2) + `, ` + s.p(3) + `, 0, ` + s.p(4) + `, '', ` + s.p(5) + `, ` + s.p(6) + `, ` + s.p(7) + `)`
	_, err = db.ExecContext(ctx, query, id, channel, payload, s.dbTime(now), tid, collectionID, recordID)
	return err
}

func (s OutboxStore) claimDue(ctx context.Context, db database.QueryExecutor, now time.Time, maxAttempts, limit int) ([]NotificationRecord, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	if err := s.deadLetterExpiredLeases(ctx, db, now, maxAttempts); err != nil {
		return nil, err
	}
	var (
		rows *sql.Rows
		err  error
	)
	if s.RequireTenantScope {
		tid, err := s.tenantID(ctx)
		if err != nil {
			return nil, err
		}
		query := `SELECT id, channel, payload, attempts, next_attempt_at, sent_at, last_error, tenant_id
			FROM notification_outbox
			WHERE sent_at IS NULL AND next_attempt_at <= ` + s.p(1) + ` AND attempts < ` + s.p(2) + ` AND tenant_id = ` + s.p(3) + `
			ORDER BY next_attempt_at ASC LIMIT ` + s.p(4)
		rows, err = db.QueryContext(ctx, query, s.dbTime(now), maxAttempts, tid, limit)
		if err != nil {
			return nil, err
		}
	} else {
		query := `SELECT id, channel, payload, attempts, next_attempt_at, sent_at, last_error, tenant_id
			FROM notification_outbox
			WHERE sent_at IS NULL AND next_attempt_at <= ` + s.p(1) + ` AND attempts < ` + s.p(2) + `
			ORDER BY next_attempt_at ASC LIMIT ` + s.p(3)
		rows, err = db.QueryContext(ctx, query, s.dbTime(now), maxAttempts, limit)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()

	var records []NotificationRecord
	for rows.Next() {
		var (
			rec      NotificationRecord
			nextRaw  any
			sentRaw  any
			lastErr  sql.NullString
			tenantID sql.NullString
		)
		if err := rows.Scan(&rec.ID, &rec.Channel, &rec.Payload, &rec.Attempts, &nextRaw, &sentRaw, &lastErr, &tenantID); err != nil {
			return nil, err
		}
		if nextRaw != nil {
			t, err := s.parseTime(nextRaw)
			if err != nil {
				return nil, err
			}
			rec.NextAttemptAt = t
		}
		if sentRaw != nil {
			t, err := s.parseTime(sentRaw)
			if err != nil {
				return nil, err
			}
			rec.SentAt = &t
		}
		rec.LastError = lastErr.String
		rec.TenantID = tenantID.String
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// Claim every selected row with a conditional UPDATE before returning it.
	// Workers that selected the same due row race here, and only the update
	// that still sees next_attempt_at <= now moves it forward. That keeps one
	// row owned by one worker; a crashed worker's lease expires and the row is
	// retried after ClaimLease.
	claimUntil := s.dbTime(now.Add(s.claimLease()))
	claimQuery := `UPDATE notification_outbox SET attempts = attempts + 1, next_attempt_at = ` + s.p(1) + `
		WHERE id = ` + s.p(2) + ` AND sent_at IS NULL AND next_attempt_at <= ` + s.p(3) + ` AND attempts < ` + s.p(4)
	claimed := make([]NotificationRecord, 0, len(records))
	for _, rec := range records {
		res, execErr := db.ExecContext(ctx, claimQuery, claimUntil, rec.ID, s.dbTime(now), maxAttempts)
		if execErr != nil {
			return nil, execErr
		}
		affected, rowsErr := res.RowsAffected()
		if rowsErr != nil {
			return nil, rowsErr
		}
		if affected == 1 {
			// attempts is both the attempt counter and this claim's ownership
			// token: a later reclaim increments it and invalidates old writes.
			rec.Attempts++
			claimed = append(claimed, rec)
		}
	}
	return claimed, nil
}

// markSent clears the row only while attempt still owns it. A late worker whose
// lease expired (another claim incremented attempts) loses the CAS and must not
// rewrite the row.
// deadLetterExpiredLeases recovers rows whose final allowed claim was taken by a
// worker that then crashed. Their attempts count is already maxAttempts, so the
// claim query below would never select them again; without this sweep they would
// stay pending forever.
func (s OutboxStore) deadLetterExpiredLeases(ctx context.Context, db database.Executor, now time.Time, maxAttempts int) error {
	deadErr := "dead_letter: lease expired after final delivery attempt"
	farFuture := now.Add(365 * 24 * time.Hour)
	query := `UPDATE notification_outbox SET next_attempt_at = ` + s.p(1) + `, last_error = ` + s.p(2) + `
		WHERE sent_at IS NULL AND next_attempt_at <= ` + s.p(3) + ` AND attempts >= ` + s.p(4)
	args := []any{s.dbTime(farFuture), deadErr, s.dbTime(now), maxAttempts}
	if s.RequireTenantScope {
		tid, err := s.tenantID(ctx)
		if err != nil {
			return err
		}
		query += ` AND tenant_id = ` + s.p(5)
		args = append(args, tid)
	}
	_, err := db.ExecContext(ctx, query, args...)
	return err
}

func (s OutboxStore) markSent(ctx context.Context, db database.Executor, id string, attempt int, sentAt time.Time) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	query := `UPDATE notification_outbox SET sent_at = ` + s.p(1) + `
		WHERE id = ` + s.p(2) + ` AND attempts = ` + s.p(3) + ` AND sent_at IS NULL`
	return s.execOwned(ctx, db, query, s.dbTime(sentAt), id, attempt)
}

func (s OutboxStore) recordRetry(ctx context.Context, db database.Executor, id string, attempt int, nextAttempt time.Time, lastErr string) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	query := `UPDATE notification_outbox SET next_attempt_at = ` + s.p(1) + `, last_error = ` + s.p(2) + `
		WHERE id = ` + s.p(3) + ` AND attempts = ` + s.p(4) + ` AND sent_at IS NULL`
	return s.execOwned(ctx, db, query, s.dbTime(nextAttempt), lastErr, id, attempt)
}

func (s OutboxStore) markDeadLetter(ctx context.Context, db database.Executor, id string, attempt int, lastErr string) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	deadErr := "dead_letter: " + lastErr
	farFuture := time.Now().UTC().Add(365 * 24 * time.Hour)
	query := `UPDATE notification_outbox SET next_attempt_at = ` + s.p(1) + `, last_error = ` + s.p(2) + `
		WHERE id = ` + s.p(3) + ` AND attempts = ` + s.p(4) + ` AND sent_at IS NULL`
	return s.execOwned(ctx, db, query, s.dbTime(farFuture), deadErr, id, attempt)
}

// renewLease pushes the claim deadline forward while the attempt still owns the
// row, so a slow provider call is not stolen by another worker.
func (s OutboxStore) renewLease(ctx context.Context, db database.Executor, id string, attempt int, until time.Time) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	query := `UPDATE notification_outbox SET next_attempt_at = ` + s.p(1) + `
		WHERE id = ` + s.p(2) + ` AND attempts = ` + s.p(3) + ` AND sent_at IS NULL`
	return s.execOwned(ctx, db, query, s.dbTime(until), id, attempt)
}

// execOwned runs an ownership-conditioned update and reports ErrLeaseLost when
// the row no longer belongs to attempt.
func (s OutboxStore) execOwned(ctx context.Context, db database.Executor, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrLeaseLost
	}
	return nil
}

// bound runs fn on db bound to the context tenant for PostgreSQL row-level
// security. The worker passes a raw *sql.DB; without the transaction-local
// app.current_tenant_id the fail-closed policy hides every named tenant's
// rows. Without a scope, or on an open transaction (its caller bound it),
// db is used as is.
func (s OutboxStore) bound(ctx context.Context, db database.Executor, fn func(database.Executor) error) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	handle, ok := db.(database.DB)
	if _, scopeErr := tenant.FromContext(ctx); s.Dialect != database.Postgres || !ok || scopeErr != nil {
		return fn(db)
	}
	return database.NewTenantTransactor(handle, s.Dialect, true).Within(ctx, fn)
}

func (s OutboxStore) Enqueue(ctx context.Context, db database.Executor, channel string, msg Message) error {
	return s.bound(ctx, db, func(exec database.Executor) error { return s.enqueue(ctx, exec, channel, msg) })
}

// EnqueueNotification validates and enqueues a channeled or templated
// NotificationRequest into notification_outbox.
func (s OutboxStore) EnqueueNotification(ctx context.Context, db database.Executor, req NotificationRequest) error {
	return s.bound(ctx, db, func(exec database.Executor) error { return s.enqueueNotification(ctx, exec, req) })
}

func (s OutboxStore) ClaimDue(ctx context.Context, db database.QueryExecutor, now time.Time, maxAttempts, limit int) (records []NotificationRecord, err error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	err = s.bound(ctx, db, func(exec database.Executor) error {
		queryer, ok := exec.(database.QueryExecutor)
		if !ok {
			return errors.New("notification claim requires a query executor")
		}
		var claimErr error
		records, claimErr = s.claimDue(ctx, queryer, now, maxAttempts, limit)
		return claimErr
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}

// MarkSent records delivery only while attempt still owns the claimed row.
func (s OutboxStore) MarkSent(ctx context.Context, db database.Executor, id string, attempt int, sentAt time.Time) error {
	return s.bound(ctx, db, func(exec database.Executor) error { return s.markSent(ctx, exec, id, attempt, sentAt) })
}

// RenewLease extends this attempt's claim while a slow send is in flight.
func (s OutboxStore) RenewLease(ctx context.Context, db database.Executor, id string, attempt int, until time.Time) error {
	return s.bound(ctx, db, func(exec database.Executor) error { return s.renewLease(ctx, exec, id, attempt, until) })
}

func (s OutboxStore) RecordRetry(ctx context.Context, db database.Executor, id string, attempts int, nextAttempt time.Time, lastErr string) error {
	return s.bound(ctx, db, func(exec database.Executor) error {
		return s.recordRetry(ctx, exec, id, attempts, nextAttempt, lastErr)
	})
}

func (s OutboxStore) MarkDeadLetter(ctx context.Context, db database.Executor, id string, attempts int, lastErr string) error {
	return s.bound(ctx, db, func(exec database.Executor) error { return s.markDeadLetter(ctx, exec, id, attempts, lastErr) })
}

type OutboxSender struct {
	Store    OutboxStore
	DB       database.Executor
	Channel  string
	Fallback Sender
}

func (s OutboxSender) Send(ctx context.Context, msg Message) error {
	if s.DB != nil {
		channel := s.Channel
		if channel == "" {
			channel = "telegram"
		}
		return s.Store.Enqueue(ctx, s.DB, channel, msg)
	}
	if s.Fallback != nil {
		return s.Fallback.Send(ctx, msg)
	}
	return errors.New("outbox sender has no db executor or fallback")
}

type Worker struct {
	DB                  database.QueryExecutor
	Store               OutboxStore
	Sender              Sender
	Provider            NotificationProvider
	ConsentChecker      ConsentChecker
	Templates           TemplateResolver
	DeliveryLogs        DeliveryLogger
	MaxDeliveryAttempts int
	InitialBackoff      time.Duration
	MaxBackoff          time.Duration
	Logger              *slog.Logger
	TenantScopes        []tenant.Scope
	GetTenantScopes     func() []tenant.Scope
}

func (w Worker) maxAttempts() int {
	if w.MaxDeliveryAttempts <= 0 {
		return 5
	}
	return w.MaxDeliveryAttempts
}

func (w Worker) initialBackoff() time.Duration {
	if w.InitialBackoff <= 0 {
		return 100 * time.Millisecond
	}
	return w.InitialBackoff
}

func (w Worker) maxBackoff() time.Duration {
	if w.MaxBackoff <= 0 {
		return 1 * time.Hour
	}
	return w.MaxBackoff
}

func (w Worker) calculateBackoff(attempts int) time.Duration {
	backoff := w.initialBackoff()
	for i := 1; i < attempts; i++ {
		backoff *= 2
		if backoff >= w.maxBackoff() {
			return w.maxBackoff()
		}
	}
	return backoff
}

// keepLease renews this attempt's claim while a send is in flight. Without it a
// provider call slower than ClaimLease would let another worker reclaim and
// redeliver the same notification. The returned function stops the heartbeat
// and must run before MarkSent/RecordRetry.
func (w Worker) keepLease(ctx context.Context, rec NotificationRecord) func() {
	if rec.ID == "" || rec.Attempts <= 0 || w.DB == nil {
		return func() {}
	}
	lease := w.Store.claimLease()
	interval := lease / 3
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	leaseCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-leaseCtx.Done():
				return
			case <-ticker.C:
				if err := w.Store.RenewLease(leaseCtx, w.DB, rec.ID, rec.Attempts, time.Now().UTC().Add(lease)); err != nil {
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (w Worker) RunOnce(ctx context.Context, now time.Time) (int, error) {
	scopes := w.TenantScopes
	if w.GetTenantScopes != nil {
		scopes = w.GetTenantScopes()
	}
	if len(scopes) > 0 {
		total := 0
		for _, scope := range scopes {
			scopedCtx := tenant.WithScope(ctx, scope)
			n, err := w.runScopedOnce(scopedCtx, now)
			if err != nil {
				return total, err
			}
			total += n
		}
		return total, nil
	}
	return w.runScopedOnce(ctx, now)
}

func (w Worker) runScopedOnce(ctx context.Context, now time.Time) (int, error) {
	records, err := w.Store.ClaimDue(ctx, w.DB, now, w.maxAttempts(), 50)
	if err != nil {
		return 0, err
	}
	processed := 0
	var writeErrs []error
	for _, rec := range records {
		if w.Provider != nil || w.ConsentChecker != nil {
			writeErrs = append(writeErrs, w.processWithProvider(ctx, rec, now)...)
			processed++
			continue
		}

		// No provider configured: the legacy Sender path still has to pass an
		// explicit consent check. Without a checker it fails closed instead of
		// bypassing consent, because a Worker is otherwise a silent send route.
		if w.ConsentChecker == nil {
			if err := w.Store.MarkDeadLetter(ctx, w.DB, rec.ID, rec.Attempts, ErrConsentCheckerRequired.Error()); err != nil {
				writeErrs = append(writeErrs, err)
			}
			if w.Logger != nil {
				w.Logger.WarnContext(ctx, "notification blocked: consent checker is not configured",
					"id", rec.ID, "channel", rec.Channel)
			}
			processed++
			continue
		}
		allowed, reason, consentErr := w.ConsentChecker.CheckConsent(ctx, ConsentCheckRequest{
			TenantID: rec.TenantID,
			Channel:  Channel(rec.Channel),
		})
		if consentErr != nil || !allowed {
			msg := reason
			if consentErr != nil {
				msg = consentErr.Error()
			}
			if msg == "" {
				msg = "consent denied"
			}
			if err := w.Store.MarkDeadLetter(ctx, w.DB, rec.ID, rec.Attempts, msg); err != nil {
				writeErrs = append(writeErrs, err)
			}
			if w.Logger != nil {
				w.Logger.WarnContext(ctx, "notification blocked by consent", "id", rec.ID, "channel", rec.Channel, "reason", msg)
			}
			processed++
			continue
		}

		var msg Message
		if err := json.Unmarshal([]byte(rec.Payload), &msg); err != nil {
			if w.Logger != nil {
				w.Logger.ErrorContext(ctx, "failed to unmarshal notification payload", "id", rec.ID, "error", err)
			}
			if err := w.Store.MarkDeadLetter(ctx, w.DB, rec.ID, rec.Attempts, "unmarshal error: "+err.Error()); err != nil {
				writeErrs = append(writeErrs, err)
			}
			continue
		}
		stopLease := w.keepLease(ctx, rec)
		sendErr := w.Sender.Send(ctx, msg)
		stopLease()
		if sendErr == nil {
			if err := w.Store.MarkSent(ctx, w.DB, rec.ID, rec.Attempts, now); err != nil {
				if errors.Is(err, ErrLeaseLost) {
					if w.Logger != nil {
						w.Logger.WarnContext(ctx, "notification lease expired before it was marked sent", "id", rec.ID)
					}
					processed++
					continue
				}
				writeErrs = append(writeErrs, err)
				if w.Logger != nil {
					w.Logger.ErrorContext(ctx, "notification was sent but marking it sent failed; retry is deduplicated by outbox id",
						"id", rec.ID, "error", err)
				}
			}
			processed++
			continue
		}

		attempts := rec.Attempts
		if attempts >= w.maxAttempts() {
			if err := w.Store.MarkDeadLetter(ctx, w.DB, rec.ID, attempts, sendErr.Error()); err != nil && !errors.Is(err, ErrLeaseLost) {
				writeErrs = append(writeErrs, err)
			}
			if w.Logger != nil {
				w.Logger.ErrorContext(ctx, "notification permanently failed, marked as dead-letter",
					"id", rec.ID, "channel", rec.Channel, "attempts", attempts, "error", sendErr)
			}
		} else {
			backoff := w.calculateBackoff(attempts)
			nextAttempt := now.Add(backoff)
			if err := w.Store.RecordRetry(ctx, w.DB, rec.ID, attempts, nextAttempt, sendErr.Error()); err != nil && !errors.Is(err, ErrLeaseLost) {
				writeErrs = append(writeErrs, err)
			}
			if w.Logger != nil {
				w.Logger.WarnContext(ctx, "notification delivery failed, scheduled retry",
					"id", rec.ID, "attempt", attempts, "next_attempt_at", nextAttempt, "error", sendErr)
			}
		}
		processed++
	}
	return processed, errors.Join(writeErrs...)
}

type outboxPayloadEnvelope struct {
	NotificationRequest
	Title      string `json:"Title,omitempty"`
	LegacyBody string `json:"Body,omitempty"`
}

func decodeOutboxRequest(rec NotificationRecord) (NotificationRequest, error) {
	var env outboxPayloadEnvelope
	if err := json.Unmarshal([]byte(rec.Payload), &env); err != nil {
		return NotificationRequest{}, err
	}
	req := env.NotificationRequest
	if req.ID == "" {
		req.ID = rec.ID
	}
	if req.TenantID == "" {
		req.TenantID = rec.TenantID
	}
	if req.Channel == "" {
		req.Channel = Channel(rec.Channel)
	}
	if req.Subject == "" && env.Title != "" {
		req.Subject = env.Title
	}
	if req.Body == "" && env.LegacyBody != "" {
		req.Body = env.LegacyBody
	}
	return req, nil
}

func (w Worker) processWithProvider(ctx context.Context, rec NotificationRecord, now time.Time) []error {
	var writeErrs []error
	req, err := decodeOutboxRequest(rec)
	if err != nil {
		if w.Logger != nil {
			w.Logger.ErrorContext(ctx, "failed to unmarshal notification payload", "id", rec.ID, "error", err)
		}
		if err := w.Store.MarkDeadLetter(ctx, w.DB, rec.ID, rec.Attempts, "unmarshal error: "+err.Error()); err != nil && !errors.Is(err, ErrLeaseLost) {
			writeErrs = append(writeErrs, err)
		}
		return writeErrs
	}

	provider := w.Provider
	if provider == nil && w.Sender != nil {
		provider = WrapSender("sender", req.Channel, w.Sender)
	}

	dispatcher := Dispatcher{
		Provider:       provider,
		ConsentChecker: w.ConsentChecker,
		Templates:      w.Templates,
		DeliveryLogs:   w.DeliveryLogs,
	}

	attempts := rec.Attempts
	stopLease := w.keepLease(ctx, rec)
	_, sendErr := dispatcher.dispatchWithAttempt(ctx, req, attempts)
	stopLease()
	if sendErr == nil {
		if err := w.Store.MarkSent(ctx, w.DB, rec.ID, attempts, now); err != nil {
			if errors.Is(err, ErrLeaseLost) {
				if w.Logger != nil {
					w.Logger.WarnContext(ctx, "notification lease expired before it was marked sent", "id", rec.ID)
				}
				return writeErrs
			}
			writeErrs = append(writeErrs, err)
			if w.Logger != nil {
				w.Logger.ErrorContext(ctx, "notification was sent but marking it sent failed; retry is deduplicated by outbox id",
					"id", rec.ID, "error", err)
			}
		}
		return writeErrs
	}

	// Explicit consent denial, missing checker, or invalid channel are non-retryable.
	if errors.Is(sendErr, ErrConsentDenied) || errors.Is(sendErr, ErrConsentCheckerRequired) || errors.Is(sendErr, ErrInvalidChannel) {
		if err := w.Store.MarkDeadLetter(ctx, w.DB, rec.ID, attempts, sendErr.Error()); err != nil && !errors.Is(err, ErrLeaseLost) {
			writeErrs = append(writeErrs, err)
		}
		if w.Logger != nil {
			w.Logger.WarnContext(ctx, "notification blocked or invalid, marked as dead-letter",
				"id", rec.ID, "channel", rec.Channel, "attempts", attempts, "error", sendErr)
		}
		return writeErrs
	}

	if attempts >= w.maxAttempts() {
		if err := w.Store.MarkDeadLetter(ctx, w.DB, rec.ID, attempts, sendErr.Error()); err != nil && !errors.Is(err, ErrLeaseLost) {
			writeErrs = append(writeErrs, err)
		}
		if w.Logger != nil {
			w.Logger.ErrorContext(ctx, "notification permanently failed, marked as dead-letter",
				"id", rec.ID, "channel", rec.Channel, "attempts", attempts, "error", sendErr)
		}
		return writeErrs
	}

	backoff := w.calculateBackoff(attempts)
	nextAttempt := now.Add(backoff)
	if err := w.Store.RecordRetry(ctx, w.DB, rec.ID, attempts, nextAttempt, sendErr.Error()); err != nil && !errors.Is(err, ErrLeaseLost) {
		writeErrs = append(writeErrs, err)
	}
	if w.Logger != nil {
		w.Logger.WarnContext(ctx, "notification delivery failed, scheduled retry",
			"id", rec.ID, "attempt", attempts, "next_attempt_at", nextAttempt, "error", sendErr)
	}
	return writeErrs
}

func (w Worker) Run(ctx context.Context, pollInterval time.Duration) error {
	if pollInterval <= 0 {
		pollInterval = 500 * time.Millisecond
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			_, _ = w.RunOnce(ctx, time.Now().UTC())
		}
	}
}
