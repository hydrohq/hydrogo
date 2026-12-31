package sqlstore

import (
	"context"
	"math/big"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/modules/ledger"
)

// TrialBalance computes exact debit/credit totals and net balances across all
// posted journals up to asOf using math/big.Rat to assert zero discrepancy.
func (s Store) TrialBalance(ctx context.Context, asOf time.Time, currency string) (ledger.TrialBalanceReport, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.TrialBalanceReport{}, err
	}
	report := ledger.TrialBalanceReport{
		AsOf:     asOf.UTC().Format("2006-01-02"),
		Currency: currency,
		Rows:     []ledger.TrialBalanceRow{},
	}
	debitRat := new(big.Rat)
	creditRat := new(big.Rat)
	netDebitRat := new(big.Rat)
	netCreditRat := new(big.Rat)

	err = s.withinQuery(ctx, func(qe database.QueryExecutor) error {
		args := []any{s.dbTime(asOf), tenantID}
		q := `SELECT a.id, a.code, a.name, a.type, a.currency,
			COALESCE(SUM(CASE WHEN j.id IS NOT NULL THEN l.debit_minor ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN j.id IS NOT NULL THEN l.credit_minor ELSE 0 END), 0)
			FROM ledger_accounts a
			LEFT JOIN ledger_lines l ON l.account_id = a.id AND l.tenant_id = a.tenant_id
			LEFT JOIN ledger_journals j ON j.id = l.journal_id AND j.tenant_id = a.tenant_id AND j.posted_at <= ` + s.p(1) + `
			WHERE a.tenant_id = ` + s.p(2)
		if currency != "" {
			q += ` AND a.currency = ` + s.p(3)
			args = append(args, currency)
		}
		q += ` GROUP BY a.id, a.code, a.name, a.type, a.currency ORDER BY a.code ASC`
		rows, qErr := qe.QueryContext(ctx, q, args...)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()

		for rows.Next() {
			var r ledger.TrialBalanceRow
			var typ string
			if scanErr := rows.Scan(&r.AccountID, &r.Code, &r.Name, &typ, &r.Currency, &r.DebitMinor, &r.CreditMinor); scanErr != nil {
				return scanErr
			}
			r.Type = ledger.AccountType(typ)
			// Only include lines from journals posted at or before asOf (NULL join yields 0).
			if r.DebitMinor > r.CreditMinor {
				r.NetDebitMinor = r.DebitMinor - r.CreditMinor
			} else if r.CreditMinor > r.DebitMinor {
				r.NetCreditMinor = r.CreditMinor - r.DebitMinor
			}
			r.DebitDecimal = ledger.FormatMinorExact(r.DebitMinor)
			r.CreditDecimal = ledger.FormatMinorExact(r.CreditMinor)
			r.NetDebitDecimal = ledger.FormatMinorExact(r.NetDebitMinor)
			r.NetCreditDecimal = ledger.FormatMinorExact(r.NetCreditMinor)
			report.Rows = append(report.Rows, r)

			debitRat.Add(debitRat, big.NewRat(r.DebitMinor, 1))
			creditRat.Add(creditRat, big.NewRat(r.CreditMinor, 1))
			netDebitRat.Add(netDebitRat, big.NewRat(r.NetDebitMinor, 1))
			netCreditRat.Add(netCreditRat, big.NewRat(r.NetCreditMinor, 1))
		}
		return rows.Err()
	})
	if err != nil {
		return ledger.TrialBalanceReport{}, err
	}

	diffRat := new(big.Rat).Sub(debitRat, creditRat)
	report.TotalDebitMinor = debitRat.Num().Int64()
	report.TotalCreditMinor = creditRat.Num().Int64()
	report.TotalNetDebitMinor = netDebitRat.Num().Int64()
	report.TotalNetCreditMinor = netCreditRat.Num().Int64()
	report.DiscrepancyMinor = diffRat.Num().Int64()
	report.Balanced = diffRat.Sign() == 0
	report.TotalDebitDecimal = ledger.FormatMinorExact(report.TotalDebitMinor)
	report.TotalCreditDecimal = ledger.FormatMinorExact(report.TotalCreditMinor)
	report.DiscrepancyDecimal = ledger.FormatMinorExact(report.DiscrepancyMinor)
	return report, nil
}

// AgingReport buckets posted AR (asset) or AP (liability) journal lines into
// 0-30, 31-60, 61-90, and 90+ day windows relative to asOf.
func (s Store) AgingReport(ctx context.Context, kind ledger.AgingKind, asOf time.Time, currency string) (ledger.AgingReport, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return ledger.AgingReport{}, err
	}
	report := ledger.AgingReport{
		Kind:     kind,
		AsOf:     asOf.UTC().Format("2006-01-02"),
		Currency: currency,
		Rows:     []ledger.AgingRow{},
	}
	asOfDay := time.Date(asOf.UTC().Year(), asOf.UTC().Month(), asOf.UTC().Day(), 0, 0, 0, 0, time.UTC)

	err = s.withinQuery(ctx, func(qe database.QueryExecutor) error {
		args := []any{tenantID, s.dbTime(asOf)}
		q := `SELECT a.id, a.code, a.name, a.type, a.currency, a.entity_type, a.entity_id,
			j.posted_at, l.debit_minor, l.credit_minor
			FROM ledger_accounts a
			JOIN ledger_lines l ON l.account_id = a.id AND l.tenant_id = a.tenant_id
			JOIN ledger_journals j ON j.id = l.journal_id AND j.tenant_id = a.tenant_id
			WHERE a.tenant_id = ` + s.p(1) + ` AND j.posted_at <= ` + s.p(2) + ` AND j.reversed_by IS NULL AND j.reverses_id IS NULL`
		if currency != "" {
			q += ` AND a.currency = ` + s.p(3)
			args = append(args, currency)
		}
		q += ` ORDER BY a.code ASC, j.posted_at ASC`
		rows, qErr := qe.QueryContext(ctx, q, args...)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()

		byAccount := make(map[string]*ledger.AgingRow)
		order := make([]string, 0)
		for rows.Next() {
			var accID, code, name, typ, curr, entType, entID string
			var postedRaw any
			var debit, credit int64
			if scanErr := rows.Scan(&accID, &code, &name, &typ, &curr, &entType, &entID, &postedRaw, &debit, &credit); scanErr != nil {
				return scanErr
			}
			acc := ledger.Account{
				ID: accID, Code: code, Name: name, Type: ledger.AccountType(typ),
				Currency: curr, EntityType: entType, EntityID: entID,
			}
			if !ledger.IsAgingAccount(kind, acc) {
				continue
			}
			postedAt, pErr := parseLedgerTime(postedRaw)
			if pErr != nil {
				return pErr
			}
			postedDay := time.Date(postedAt.UTC().Year(), postedAt.UTC().Month(), postedAt.UTC().Day(), 0, 0, 0, 0, time.UTC)
			ageDays := int(asOfDay.Sub(postedDay).Hours() / 24)
			if ageDays < 0 {
				ageDays = 0
			}
			var delta int64
			if kind == ledger.AgingReceivable {
				delta = debit - credit
			} else {
				delta = credit - debit
			}
			row, exists := byAccount[accID]
			if !exists {
				row = &ledger.AgingRow{
					AccountID: accID, Code: code, Name: name,
					EntityType: entType, EntityID: entID, Currency: curr,
				}
				byAccount[accID] = row
				order = append(order, accID)
			}
			switch {
			case ageDays <= 30:
				row.Current0To30Minor += delta
			case ageDays <= 60:
				row.Days31To60Minor += delta
			case ageDays <= 90:
				row.Days61To90Minor += delta
			default:
				row.DaysOver90Minor += delta
			}
			row.TotalMinor += delta
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range order {
			r := *byAccount[id]
			if r.TotalMinor == 0 {
				continue
			}
			// Net contra-side credits FIFO against oldest open buckets so settled
			// invoices do not stay stranded in aged windows.
			buckets := []*int64{&r.DaysOver90Minor, &r.Days61To90Minor, &r.Days31To60Minor, &r.Current0To30Minor}
			if r.TotalMinor > 0 {
				var offset int64
				for _, b := range buckets {
					if *b < 0 {
						offset += -(*b)
						*b = 0
					}
				}
				for _, b := range buckets {
					if offset == 0 {
						break
					}
					if *b > 0 {
						if *b >= offset {
							*b -= offset
							offset = 0
						} else {
							offset -= *b
							*b = 0
						}
					}
				}
			}
			r.Current0To30Decimal = ledger.FormatMinorExact(r.Current0To30Minor)
			r.Days31To60Decimal = ledger.FormatMinorExact(r.Days31To60Minor)
			r.Days61To90Decimal = ledger.FormatMinorExact(r.Days61To90Minor)
			r.DaysOver90Decimal = ledger.FormatMinorExact(r.DaysOver90Minor)
			r.TotalDecimal = ledger.FormatMinorExact(r.TotalMinor)
			report.Rows = append(report.Rows, r)
			report.Total0To30Minor += r.Current0To30Minor
			report.Total31To60Minor += r.Days31To60Minor
			report.Total61To90Minor += r.Days61To90Minor
			report.TotalOver90Minor += r.DaysOver90Minor
			report.GrandTotalMinor += r.TotalMinor
		}
		return nil
	})
	if err != nil {
		return ledger.AgingReport{}, err
	}
	report.Total0To30Decimal = ledger.FormatMinorExact(report.Total0To30Minor)
	report.Total31To60Decimal = ledger.FormatMinorExact(report.Total31To60Minor)
	report.Total61To90Decimal = ledger.FormatMinorExact(report.Total61To90Minor)
	report.TotalOver90Decimal = ledger.FormatMinorExact(report.TotalOver90Minor)
	report.GrandTotalDecimal = ledger.FormatMinorExact(report.GrandTotalMinor)
	return report, nil
}

func parseLedgerTime(raw any) (time.Time, error) {
	switch v := raw.(type) {
	case time.Time:
		return v.UTC(), nil
	case string:
		trimmed := strings.TrimSpace(v)
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, trimmed); err == nil {
				return t.UTC(), nil
			}
		}
		return time.Parse(time.RFC3339, trimmed)
	case []byte:
		return parseLedgerTime(string(v))
	default:
		return time.Time{}, nil
	}
}
