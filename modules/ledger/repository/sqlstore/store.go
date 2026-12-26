package sqlstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/modules/ledger"
)

const sqliteTimeLayout = "2006-01-02T15:04:05.000000000Z"

// Store implements ledger.Repository for SQLite, PostgreSQL, and MySQL with tenant isolation.
type Store struct {
	DB                 *sql.DB
	Dialect            database.Dialect
	RequireTenantScope bool
}

func (s Store) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s Store) dbTime(t time.Time) any {
	utc := t.UTC()
	if s.Dialect == database.SQLite {
		return utc.Format(sqliteTimeLayout)
	}
	return utc
}

func (s Store) dbBool(v bool) any {
	if s.Dialect == database.Postgres {
		return v
	}
	if v {
		return 1
	}
	return 0
}

func (s Store) tenantID(ctx context.Context) (string, error) {
	if s.RequireTenantScope {
		scope, err := tenant.Require(ctx)
		if err != nil {
			return "", err
		}
		return scope.TenantID, nil
	}
	if scope, err := tenant.FromContext(ctx); err == nil {
		return scope.TenantID, nil
	}
	return "", nil
}

func (s Store) within(ctx context.Context, fn func(database.Executor) error) error {
	if s.DB == nil {
		return errors.New("ledger database is not configured")
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, fn)
}

func (s Store) withinQuery(ctx context.Context, fn func(database.QueryExecutor) error) error {
	if s.DB == nil {
		return errors.New("ledger database is not configured")
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, fn)
}

func (s Store) CreateAccount(ctx context.Context, acc ledger.Account) (ledger.Account, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.Account{}, err
	}
	acc.TenantID = tenantID
	err = s.within(ctx, func(exec database.Executor) error {
		q := `INSERT INTO ledger_accounts
			(id, tenant_id, code, name, type, currency, entity_type, entity_id, active, created_at, updated_at)
			VALUES (` + s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `,` + s.p(10) + `,` + s.p(11) + `)`
		_, insertErr := exec.ExecContext(ctx, q,
			acc.ID, tenantID, acc.Code, acc.Name, string(acc.Type), acc.Currency,
			acc.EntityType, acc.EntityID, s.dbBool(acc.Active), s.dbTime(acc.CreatedAt), s.dbTime(acc.UpdatedAt),
		)
		return insertErr
	})
	if err != nil {
		if database.IsUniqueViolation(err) {
			return ledger.Account{}, ledger.ErrDuplicateAccountCode
		}
		return ledger.Account{}, err
	}
	return acc, nil
}

func (s Store) GetAccount(ctx context.Context, id string) (ledger.Account, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.Account{}, err
	}
	var out ledger.Account
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		var loadErr error
		out, loadErr = s.getAccountTx(ctx, qExec, tenantID, id)
		return loadErr
	})
	return out, err
}

func (s Store) getAccountTx(ctx context.Context, qExec database.QueryExecutor, tenantID, id string) (ledger.Account, error) {
	var acc ledger.Account
	var activeRaw, createdRaw, updatedRaw any
	var typeRaw string
	q := `SELECT id, tenant_id, code, name, type, currency, entity_type, entity_id, active, created_at, updated_at
		FROM ledger_accounts WHERE id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2)
	err := qExec.QueryRowContext(ctx, q, id, tenantID).Scan(
		&acc.ID, &acc.TenantID, &acc.Code, &acc.Name, &typeRaw, &acc.Currency,
		&acc.EntityType, &acc.EntityID, &activeRaw, &createdRaw, &updatedRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ledger.Account{}, ledger.ErrAccountNotFound
	}
	if err != nil {
		return ledger.Account{}, err
	}
	acc.Type = ledger.AccountType(typeRaw)
	acc.Active = parseDBBool(activeRaw)
	if acc.CreatedAt, err = parseDBTime(createdRaw); err != nil {
		return ledger.Account{}, err
	}
	if acc.UpdatedAt, err = parseDBTime(updatedRaw); err != nil {
		return ledger.Account{}, err
	}
	return acc, nil
}

func (s Store) ListAccounts(ctx context.Context) ([]ledger.AccountSummary, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	var out []ledger.AccountSummary
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT a.id, a.tenant_id, a.code, a.name, a.type, a.currency, a.entity_type, a.entity_id, a.active, a.created_at, a.updated_at,
			COALESCE(SUM(l.debit_minor), 0), COALESCE(SUM(l.credit_minor), 0)
			FROM ledger_accounts a
			LEFT JOIN ledger_lines l ON l.account_id = a.id AND l.tenant_id = a.tenant_id
			WHERE a.tenant_id = ` + s.p(1) + `
			GROUP BY a.id, a.tenant_id, a.code, a.name, a.type, a.currency, a.entity_type, a.entity_id, a.active, a.created_at, a.updated_at
			ORDER BY a.code ASC`
		rows, err := qExec.QueryContext(ctx, q, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var acc ledger.Account
			var activeRaw, createdRaw, updatedRaw any
			var typeRaw string
			var debitTotal, creditTotal int64
			if err := rows.Scan(
				&acc.ID, &acc.TenantID, &acc.Code, &acc.Name, &typeRaw, &acc.Currency,
				&acc.EntityType, &acc.EntityID, &activeRaw, &createdRaw, &updatedRaw,
				&debitTotal, &creditTotal,
			); err != nil {
				return err
			}
			acc.Type = ledger.AccountType(typeRaw)
			acc.Active = parseDBBool(activeRaw)
			if acc.CreatedAt, err = parseDBTime(createdRaw); err != nil {
				return err
			}
			if acc.UpdatedAt, err = parseDBTime(updatedRaw); err != nil {
				return err
			}
			out = append(out, ledger.AccountSummary{
				Account:          acc,
				DebitTotalMinor:  debitTotal,
				CreditTotalMinor: creditTotal,
				BalanceMinor:     ledger.NormalBalanceMinor(acc.Type, debitTotal, creditTotal),
			})
		}
		return rows.Err()
	})
	return out, err
}

func (s Store) PostJournal(ctx context.Context, in ledger.PostJournalInput, fingerprint string) (ledger.Journal, bool, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.Journal{}, false, err
	}
	now := time.Now().UTC()
	postedAt := in.PostedAt.UTC()
	if postedAt.IsZero() {
		postedAt = now
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)

	var (
		out     ledger.Journal
		created bool
	)
	err = s.within(ctx, func(exec database.Executor) error {
		qExec := exec.(database.QueryExecutor)
		if idemKey != "" {
			existing, existingFP, found, err := s.findJournalByIdempotency(ctx, qExec, tenantID, idemKey)
			if err != nil {
				return err
			}
			if found {
				if existingFP != fingerprint {
					return ledger.ErrIdempotencyConflict
				}
				out = existing
				created = false
				return nil
			}
		}

		var resolvedCurrency string
		for _, line := range in.Lines {
			acc, err := s.getAccountTx(ctx, qExec, tenantID, line.AccountID)
			if err != nil {
				return err
			}
			if !acc.Active {
				return ledger.ErrAccountInactive
			}
			if resolvedCurrency == "" {
				resolvedCurrency = acc.Currency
			} else if resolvedCurrency != acc.Currency {
				return ledger.ErrMixedCurrencies
			}
			if in.Currency != "" && in.Currency != acc.Currency {
				return ledger.ErrMixedCurrencies
			}
		}

		journalID := newID("ljrn_")
		var dbIdem sql.NullString
		if idemKey != "" {
			dbIdem = sql.NullString{String: idemKey, Valid: true}
		}
		qInsertJ := `INSERT INTO ledger_journals
			(id, tenant_id, posted_at, reference_type, reference_id, idempotency_key, request_fingerprint, memo, created_by, created_at)
			VALUES (` + s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `,` + s.p(10) + `)`
		if _, err := exec.ExecContext(ctx, qInsertJ,
			journalID, tenantID, s.dbTime(postedAt), in.ReferenceType, in.ReferenceID,
			dbIdem, fingerprint, in.Memo, in.CreatedBy, s.dbTime(now),
		); err != nil {
			return err
		}

		lines := make([]ledger.JournalLine, 0, len(in.Lines))
		qInsertLine := `INSERT INTO ledger_lines
			(id, tenant_id, journal_id, account_id, debit_minor, credit_minor, memo, created_at)
			VALUES (` + s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `)`
		for i, line := range in.Lines {
			lineID := newID("llin_")
			lineCreated := now.Add(time.Duration(i) * time.Microsecond)
			if _, err := exec.ExecContext(ctx, qInsertLine,
				lineID, tenantID, journalID, line.AccountID, line.DebitMinor, line.CreditMinor, line.Memo, s.dbTime(lineCreated),
			); err != nil {
				return err
			}
			lines = append(lines, ledger.JournalLine{
				ID:          lineID,
				TenantID:    tenantID,
				JournalID:   journalID,
				AccountID:   line.AccountID,
				DebitMinor:  line.DebitMinor,
				CreditMinor: line.CreditMinor,
				Memo:        line.Memo,
				CreatedAt:   lineCreated,
			})
		}

		out = ledger.Journal{
			ID:            journalID,
			TenantID:      tenantID,
			PostedAt:      postedAt,
			ReferenceType: in.ReferenceType,
			ReferenceID:   in.ReferenceID,
			Memo:          in.Memo,
			CreatedBy:     in.CreatedBy,
			CreatedAt:     now,
			Lines:         lines,
		}
		created = true
		return nil
	})
	if err != nil && idemKey != "" && database.IsUniqueViolation(err) {
		var existing ledger.Journal
		var existingFP string
		var found bool
		lookupErr := s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
			var findErr error
			existing, existingFP, found, findErr = s.findJournalByIdempotency(ctx, qExec, tenantID, idemKey)
			return findErr
		})
		if lookupErr == nil && found {
			if existingFP != fingerprint {
				return ledger.Journal{}, false, ledger.ErrIdempotencyConflict
			}
			return existing, false, nil
		}
	}
	return out, created, err
}

func (s Store) GetJournal(ctx context.Context, id string) (ledger.Journal, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.Journal{}, err
	}
	var out ledger.Journal
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		var loadErr error
		out, _, loadErr = s.getJournalTx(ctx, qExec, tenantID, id)
		return loadErr
	})
	return out, err
}

func (s Store) ReverseJournal(ctx context.Context, journalID, actorID, reason string, now time.Time) (ledger.Journal, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.Journal{}, err
	}
	utcNow := now.UTC()
	var revJournal ledger.Journal
	err = s.within(ctx, func(exec database.Executor) error {
		qExec := exec.(database.QueryExecutor)
		orig, _, err := s.getJournalTx(ctx, qExec, tenantID, journalID)
		if err != nil {
			return err
		}
		if orig.ReversedBy != "" || orig.ReversesID != "" {
			return ledger.ErrAlreadyReversed
		}

		revID := newID("ljrn_")
		qCAS := `UPDATE ledger_journals SET reversed_by = ` + s.p(1) + `
			WHERE id = ` + s.p(2) + ` AND tenant_id = ` + s.p(3) + ` AND (reversed_by IS NULL OR reversed_by = '')`
		res, err := exec.ExecContext(ctx, qCAS, revID, orig.ID, tenantID)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ledger.ErrAlreadyReversed
		}

		qInsertRev := `INSERT INTO ledger_journals
			(id, tenant_id, posted_at, reference_type, reference_id, memo, reverses_id, created_by, created_at)
			VALUES (` + s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `)`
		if _, err := exec.ExecContext(ctx, qInsertRev,
			revID, tenantID, s.dbTime(utcNow), orig.ReferenceType, orig.ReferenceID, reason, orig.ID, actorID, s.dbTime(utcNow),
		); err != nil {
			return err
		}

		lines := make([]ledger.JournalLine, 0, len(orig.Lines))
		qLine := `INSERT INTO ledger_lines
			(id, tenant_id, journal_id, account_id, debit_minor, credit_minor, memo, created_at)
			VALUES (` + s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `)`
		for i, origLine := range orig.Lines {
			lineID := newID("llin_")
			lineCreated := utcNow.Add(time.Duration(i) * time.Microsecond)
			if _, err := exec.ExecContext(ctx, qLine,
				lineID, tenantID, revID, origLine.AccountID, origLine.CreditMinor, origLine.DebitMinor, reason, s.dbTime(lineCreated),
			); err != nil {
				return err
			}
			lines = append(lines, ledger.JournalLine{
				ID:          lineID,
				TenantID:    tenantID,
				JournalID:   revID,
				AccountID:   origLine.AccountID,
				DebitMinor:  origLine.CreditMinor,
				CreditMinor: origLine.DebitMinor,
				Memo:        reason,
				CreatedAt:   lineCreated,
			})
		}

		revJournal = ledger.Journal{
			ID:            revID,
			TenantID:      tenantID,
			PostedAt:      utcNow,
			ReferenceType: orig.ReferenceType,
			ReferenceID:   orig.ReferenceID,
			Memo:          reason,
			ReversesID:    orig.ID,
			CreatedBy:     actorID,
			CreatedAt:     utcNow,
			Lines:         lines,
		}
		return nil
	})
	return revJournal, err
}

func (s Store) GetBalance(ctx context.Context, accountID string) (ledger.AccountBalance, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.AccountBalance{}, err
	}
	var out ledger.AccountBalance
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		acc, err := s.getAccountTx(ctx, qExec, tenantID, accountID)
		if err != nil {
			return err
		}
		var debitTotal, creditTotal int64
		q := `SELECT COALESCE(SUM(debit_minor), 0), COALESCE(SUM(credit_minor), 0)
			FROM ledger_lines WHERE account_id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2)
		if err := qExec.QueryRowContext(ctx, q, acc.ID, tenantID).Scan(&debitTotal, &creditTotal); err != nil {
			return err
		}
		out = ledger.AccountBalance{
			Account:          acc,
			DebitTotalMinor:  debitTotal,
			CreditTotalMinor: creditTotal,
			BalanceMinor:     ledger.NormalBalanceMinor(acc.Type, debitTotal, creditTotal),
		}
		return nil
	})
	return out, err
}

func (s Store) GetStatement(ctx context.Context, q ledger.StatementQuery) (ledger.StatementPage, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.StatementPage{}, err
	}
	var out ledger.StatementPage
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		acc, err := s.getAccountTx(ctx, qExec, tenantID, q.AccountID)
		if err != nil {
			return err
		}

		// Compute opening balance strictly before From (if given).
		var openingMinor int64
		if q.From != nil {
			var preD, preC int64
			qPre := `SELECT COALESCE(SUM(l.debit_minor), 0), COALESCE(SUM(l.credit_minor), 0)
				FROM ledger_lines l
				JOIN ledger_journals j ON j.id = l.journal_id AND j.tenant_id = l.tenant_id
				WHERE l.account_id = ` + s.p(1) + ` AND l.tenant_id = ` + s.p(2) + ` AND j.posted_at < ` + s.p(3)
			if err := qExec.QueryRowContext(ctx, qPre, acc.ID, tenantID, s.dbTime(*q.From)).Scan(&preD, &preC); err != nil {
				return err
			}
			openingMinor = ledger.NormalBalanceMinor(acc.Type, preD, preC)
		}

		args := []any{acc.ID, tenantID}
		where := `l.account_id = ` + s.p(1) + ` AND l.tenant_id = ` + s.p(2)
		idx := 3
		if q.From != nil {
			where += ` AND j.posted_at >= ` + s.p(idx)
			args = append(args, s.dbTime(*q.From))
			idx++
		}
		if q.To != nil {
			where += ` AND j.posted_at <= ` + s.p(idx)
			args = append(args, s.dbTime(*q.To))
			idx++
		}

		var totalCount int
		qCount := `SELECT COUNT(*) FROM ledger_lines l
			JOIN ledger_journals j ON j.id = l.journal_id AND j.tenant_id = l.tenant_id
			WHERE ` + where
		if err := qExec.QueryRowContext(ctx, qCount, args...).Scan(&totalCount); err != nil {
			return err
		}

		offset := q.Offset
		if offset < 0 {
			offset = 0
		}
		limit := q.Limit
		if limit < 0 {
			limit = 0
		}
		pageOpeningMinor := openingMinor
		if offset > 0 {
			openingArgs := append([]any(nil), args...)
			openingArgs = append(openingArgs, offset)
			qPageOpening := `SELECT COALESCE(SUM(debit_minor), 0), COALESCE(SUM(credit_minor), 0) FROM (
				SELECT l.debit_minor AS debit_minor, l.credit_minor AS credit_minor
				FROM ledger_lines l
				JOIN ledger_journals j ON j.id = l.journal_id AND j.tenant_id = l.tenant_id
				WHERE ` + where + `
				ORDER BY j.posted_at ASC, l.created_at ASC, l.id ASC
				LIMIT ` + s.p(idx) + `
			) page_rows`
			var offsetDebit, offsetCredit int64
			if err := qExec.QueryRowContext(ctx, qPageOpening, openingArgs...).Scan(&offsetDebit, &offsetCredit); err != nil {
				return err
			}
			pageOpeningMinor += ledger.NormalBalanceMinor(acc.Type, offsetDebit, offsetCredit)
		}

		rowArgs := append([]any(nil), args...)
		rowArgs = append(rowArgs, limit, offset)
		qRows := `SELECT l.id, l.journal_id, j.posted_at, j.reference_type, j.reference_id,
			j.memo, l.memo, COALESCE(j.reversed_by,''), COALESCE(j.reverses_id,''),
			l.debit_minor, l.credit_minor
			FROM ledger_lines l
			JOIN ledger_journals j ON j.id = l.journal_id AND j.tenant_id = l.tenant_id
			WHERE ` + where + `
			ORDER BY j.posted_at ASC, l.created_at ASC, l.id ASC
			LIMIT ` + s.p(idx) + ` OFFSET ` + s.p(idx+1)
		rows, err := qExec.QueryContext(ctx, qRows, rowArgs...)
		if err != nil {
			return err
		}
		defer rows.Close()

		running := pageOpeningMinor
		entries := make([]ledger.StatementEntry, 0, limit)
		for rows.Next() {
			var e ledger.StatementEntry
			var postedRaw any
			if err := rows.Scan(
				&e.LineID, &e.JournalID, &postedRaw, &e.ReferenceType, &e.ReferenceID,
				&e.JournalMemo, &e.LineMemo, &e.ReversedBy, &e.ReversesID,
				&e.DebitMinor, &e.CreditMinor,
			); err != nil {
				return err
			}
			if e.PostedAt, err = parseDBTime(postedRaw); err != nil {
				return err
			}
			delta := ledger.NormalBalanceMinor(acc.Type, e.DebitMinor, e.CreditMinor)
			if (delta > 0 && running > math.MaxInt64-delta) || (delta < 0 && running < math.MinInt64-delta) {
				return errors.New("ledger running balance overflow")
			}
			running += delta
			e.BalanceAfterMinor = running
			entries = append(entries, e)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		out = ledger.StatementPage{
			Account:             acc,
			OpeningBalanceMinor: openingMinor,
			Entries:             entries,
			TotalCount:          totalCount,
			Limit:               q.Limit,
			Offset:              q.Offset,
			HasMore:             offset+len(entries) < totalCount,
		}
		return nil
	})
	return out, err
}

func (s Store) ReconcileDay(ctx context.Context, accountID string, dayStart time.Time) (ledger.DailyReconciliation, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.DailyReconciliation{}, err
	}
	dayUTC := dayStart.UTC().Truncate(24 * time.Hour)
	dayEnd := dayUTC.Add(24 * time.Hour)

	var out ledger.DailyReconciliation
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		acc, err := s.getAccountTx(ctx, qExec, tenantID, accountID)
		if err != nil {
			return err
		}
		var preD, preC, dayD, dayC int64
		var jCount int
		qPre := `SELECT COALESCE(SUM(l.debit_minor), 0), COALESCE(SUM(l.credit_minor), 0)
			FROM ledger_lines l
			JOIN ledger_journals j ON j.id = l.journal_id AND j.tenant_id = l.tenant_id
			WHERE l.account_id = ` + s.p(1) + ` AND l.tenant_id = ` + s.p(2) + ` AND j.posted_at < ` + s.p(3)
		if err := qExec.QueryRowContext(ctx, qPre, acc.ID, tenantID, s.dbTime(dayUTC)).Scan(&preD, &preC); err != nil {
			return err
		}

		qDay := `SELECT COALESCE(SUM(l.debit_minor), 0), COALESCE(SUM(l.credit_minor), 0), COUNT(DISTINCT l.journal_id)
			FROM ledger_lines l
			JOIN ledger_journals j ON j.id = l.journal_id AND j.tenant_id = l.tenant_id
			WHERE l.account_id = ` + s.p(1) + ` AND l.tenant_id = ` + s.p(2) + ` AND j.posted_at >= ` + s.p(3) + ` AND j.posted_at < ` + s.p(4)
		if err := qExec.QueryRowContext(ctx, qDay, acc.ID, tenantID, s.dbTime(dayUTC), s.dbTime(dayEnd)).Scan(&dayD, &dayC, &jCount); err != nil {
			return err
		}

		opening := ledger.NormalBalanceMinor(acc.Type, preD, preC)
		dayDelta := ledger.NormalBalanceMinor(acc.Type, dayD, dayC)
		if (dayDelta > 0 && opening > math.MaxInt64-dayDelta) || (dayDelta < 0 && opening < math.MinInt64-dayDelta) {
			return errors.New("ledger closing balance overflow")
		}
		closing := opening + dayDelta
		out = ledger.DailyReconciliation{
			Account:             acc,
			Date:                dayUTC.Format("2006-01-02"),
			OpeningBalanceMinor: opening,
			DayDebitMinor:       dayD,
			DayCreditMinor:      dayC,
			ClosingBalanceMinor: closing,
			JournalCount:        jCount,
		}
		return nil
	})
	return out, err
}

func (s Store) getJournalTx(ctx context.Context, qExec database.QueryExecutor, tenantID, id string) (ledger.Journal, string, error) {
	var j ledger.Journal
	var postedRaw, createdRaw any
	var fingerprint string
	q := `SELECT id, tenant_id, posted_at, reference_type, reference_id, request_fingerprint, memo, COALESCE(reversed_by,''), COALESCE(reverses_id,''), created_by, created_at
		FROM ledger_journals WHERE id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2)
	err := qExec.QueryRowContext(ctx, q, id, tenantID).Scan(
		&j.ID, &j.TenantID, &postedRaw, &j.ReferenceType, &j.ReferenceID, &fingerprint,
		&j.Memo, &j.ReversedBy, &j.ReversesID, &j.CreatedBy, &createdRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ledger.Journal{}, "", ledger.ErrJournalNotFound
	}
	if err != nil {
		return ledger.Journal{}, "", err
	}
	if j.PostedAt, err = parseDBTime(postedRaw); err != nil {
		return ledger.Journal{}, "", err
	}
	if j.CreatedAt, err = parseDBTime(createdRaw); err != nil {
		return ledger.Journal{}, "", err
	}
	qLines := `SELECT id, tenant_id, journal_id, account_id, debit_minor, credit_minor, memo, created_at
		FROM ledger_lines WHERE journal_id = ` + s.p(1) + ` AND tenant_id = ` + s.p(2) + ` ORDER BY created_at ASC, id ASC`
	rows, err := qExec.QueryContext(ctx, qLines, j.ID, tenantID)
	if err != nil {
		return ledger.Journal{}, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var l ledger.JournalLine
		var lCreated any
		if err := rows.Scan(&l.ID, &l.TenantID, &l.JournalID, &l.AccountID, &l.DebitMinor, &l.CreditMinor, &l.Memo, &lCreated); err != nil {
			return ledger.Journal{}, "", err
		}
		if l.CreatedAt, err = parseDBTime(lCreated); err != nil {
			return ledger.Journal{}, "", err
		}
		j.Lines = append(j.Lines, l)
	}
	return j, fingerprint, rows.Err()
}

func (s Store) findJournalByIdempotency(ctx context.Context, qExec database.QueryExecutor, tenantID, key string) (ledger.Journal, string, bool, error) {
	var id string
	q := `SELECT id FROM ledger_journals WHERE tenant_id = ` + s.p(1) + ` AND idempotency_key = ` + s.p(2) + ` LIMIT 1`
	err := qExec.QueryRowContext(ctx, q, tenantID, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ledger.Journal{}, "", false, nil
	}
	if err != nil {
		return ledger.Journal{}, "", false, err
	}
	j, fp, err := s.getJournalTx(ctx, qExec, tenantID, id)
	if err != nil {
		return ledger.Journal{}, "", false, err
	}
	return j, fp, true, nil
}

func parseDBBool(v any) bool {
	switch typed := v.(type) {
	case bool:
		return typed
	case int64:
		return typed != 0
	case int:
		return typed != 0
	case string:
		return typed == "1" || strings.EqualFold(typed, "true")
	case []byte:
		return parseDBBool(string(typed))
	default:
		return false
	}
}

func parseDBTime(v any) (time.Time, error) {
	switch typed := v.(type) {
	case time.Time:
		return typed.UTC(), nil
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999"} {
			if t, err := time.Parse(layout, typed); err == nil {
				return t.UTC(), nil
			}
		}
		return time.Time{}, fmt.Errorf("unsupported ledger time %q", typed)
	case []byte:
		return parseDBTime(string(typed))
	default:
		return time.Time{}, fmt.Errorf("unsupported ledger time type %T", v)
	}
}

func newID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}
