package ledger

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"
)

// AgingKind selects Accounts Receivable ("ar") or Accounts Payable ("ap") aging.
type AgingKind string

const (
	AgingReceivable AgingKind = "ar"
	AgingPayable    AgingKind = "ap"
)

var (
	ErrInvalidAgingKind = errors.New("ledger: aging kind must be ar or ap")
	ErrReportNotEnabled = errors.New("ledger: financial statement reporting is not supported by this repository")
)

// FormatMinorExact formats integer minor units (cents/kuruş) as an exact
// two-decimal string using math/big.Rat with zero floating-point drift.
func FormatMinorExact(minor int64) string {
	return new(big.Rat).SetFrac64(minor, 100).FloatString(2)
}

// TrialBalanceRow summarizes one account's cumulative debits, credits, and net
// normal balance up to the report's as_of date.
type TrialBalanceRow struct {
	AccountID        string      `json:"account_id"`
	Code             string      `json:"code"`
	Name             string      `json:"name"`
	Type             AccountType `json:"type"`
	Currency         string      `json:"currency"`
	DebitMinor       int64       `json:"debit_minor"`
	CreditMinor      int64       `json:"credit_minor"`
	NetDebitMinor    int64       `json:"net_debit_minor"`
	NetCreditMinor   int64       `json:"net_credit_minor"`
	DebitDecimal     string      `json:"debit_decimal"`
	CreditDecimal    string      `json:"credit_decimal"`
	NetDebitDecimal  string      `json:"net_debit_decimal"`
	NetCreditDecimal string      `json:"net_credit_decimal"`
}

// TrialBalanceReport verifies that total posted debits equal total posted
// credits across all matching accounts using exact big.Rat arithmetic.
type TrialBalanceReport struct {
	AsOf                string            `json:"as_of"`
	Currency            string            `json:"currency,omitempty"`
	Rows                []TrialBalanceRow `json:"rows"`
	TotalDebitMinor     int64             `json:"total_debit_minor"`
	TotalCreditMinor    int64             `json:"total_credit_minor"`
	TotalNetDebitMinor  int64             `json:"total_net_debit_minor"`
	TotalNetCreditMinor int64             `json:"total_net_credit_minor"`
	DiscrepancyMinor    int64             `json:"discrepancy_minor"`
	Balanced            bool              `json:"balanced"`
	TotalDebitDecimal   string            `json:"total_debit_decimal"`
	TotalCreditDecimal  string            `json:"total_credit_decimal"`
	DiscrepancyDecimal  string            `json:"discrepancy_decimal"`
}

// AgingRow breaks one AR or AP account balance into 30/60/90-day buckets.
type AgingRow struct {
	AccountID           string `json:"account_id"`
	Code                string `json:"code"`
	Name                string `json:"name"`
	EntityType          string `json:"entity_type,omitempty"`
	EntityID            string `json:"entity_id,omitempty"`
	Currency            string `json:"currency"`
	Current0To30Minor   int64  `json:"current_0_30_minor"`
	Days31To60Minor     int64  `json:"days_31_60_minor"`
	Days61To90Minor     int64  `json:"days_61_90_minor"`
	DaysOver90Minor     int64  `json:"days_over_90_minor"`
	TotalMinor          int64  `json:"total_minor"`
	Current0To30Decimal string `json:"current_0_30_decimal"`
	Days31To60Decimal   string `json:"days_31_60_decimal"`
	Days61To90Decimal   string `json:"days_61_90_decimal"`
	DaysOver90Decimal   string `json:"days_over_90_decimal"`
	TotalDecimal        string `json:"total_decimal"`
}

// AgingReport summarizes Accounts Receivable or Accounts Payable aging as of a date.
type AgingReport struct {
	Kind               AgingKind  `json:"kind"`
	AsOf               string     `json:"as_of"`
	Currency           string     `json:"currency,omitempty"`
	Rows               []AgingRow `json:"rows"`
	Total0To30Minor    int64      `json:"total_0_30_minor"`
	Total31To60Minor   int64      `json:"total_31_60_minor"`
	Total61To90Minor   int64      `json:"total_61_90_minor"`
	TotalOver90Minor   int64      `json:"total_over_90_minor"`
	GrandTotalMinor    int64      `json:"grand_total_minor"`
	Total0To30Decimal  string     `json:"total_0_30_decimal"`
	Total31To60Decimal string     `json:"total_31_60_decimal"`
	Total61To90Decimal string     `json:"total_61_90_decimal"`
	TotalOver90Decimal string     `json:"total_over_90_decimal"`
	GrandTotalDecimal  string     `json:"grand_total_decimal"`
}

// StatementReporter is optionally implemented by ledger repositories that
// generate Trial Balance and AR/AP aging financial statements.
type StatementReporter interface {
	TrialBalance(ctx context.Context, asOf time.Time, currency string) (TrialBalanceReport, error)
	AgingReport(ctx context.Context, kind AgingKind, asOf time.Time, currency string) (AgingReport, error)
}

func ParseAgingKind(raw string) (AgingKind, error) {
	switch AgingKind(strings.ToLower(strings.TrimSpace(raw))) {
	case AgingReceivable:
		return AgingReceivable, nil
	case AgingPayable:
		return AgingPayable, nil
	default:
		return "", ErrInvalidAgingKind
	}
}

func (s Service) parseAsOf(asOfStr string) (time.Time, error) {
	trimmed := strings.TrimSpace(asOfStr)
	if trimmed == "" {
		now := s.now().UTC()
		return time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 999999999, time.UTC), nil
	}
	if parsed, err := time.Parse("2006-01-02", trimmed); err == nil {
		return parsed.UTC().Add(24*time.Hour - time.Nanosecond), nil
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}, errors.New("ledger: as_of must be YYYY-MM-DD or RFC3339")
	}
	return parsed.UTC(), nil
}

func (s Service) TrialBalance(ctx context.Context, asOfStr, currency string) (TrialBalanceReport, error) {
	reporter, ok := s.Repository.(StatementReporter)
	if !ok {
		return TrialBalanceReport{}, ErrReportNotEnabled
	}
	asOf, err := s.parseAsOf(asOfStr)
	if err != nil {
		return TrialBalanceReport{}, err
	}
	curr := strings.ToUpper(strings.TrimSpace(currency))
	if curr != "" && !currencyPattern.MatchString(curr) {
		return TrialBalanceReport{}, ErrInvalidCurrency
	}
	return reporter.TrialBalance(ctx, asOf, curr)
}

func (s Service) AgingReport(ctx context.Context, kind AgingKind, asOfStr, currency string) (AgingReport, error) {
	reporter, ok := s.Repository.(StatementReporter)
	if !ok {
		return AgingReport{}, ErrReportNotEnabled
	}
	parsedKind, err := ParseAgingKind(string(kind))
	if err != nil {
		return AgingReport{}, err
	}
	asOf, err := s.parseAsOf(asOfStr)
	if err != nil {
		return AgingReport{}, err
	}
	curr := strings.ToUpper(strings.TrimSpace(currency))
	if curr != "" && !currencyPattern.MatchString(curr) {
		return AgingReport{}, ErrInvalidCurrency
	}
	return reporter.AgingReport(ctx, parsedKind, asOf, curr)
}

// IsAgingAccount reports whether an account participates in AR or AP aging.
func IsAgingAccount(kind AgingKind, acc Account) bool {
	code := strings.ToLower(strings.TrimSpace(acc.Code))
	ent := strings.ToLower(strings.TrimSpace(acc.EntityType))
	switch kind {
	case AgingReceivable:
		if acc.Type != AccountAsset {
			return false
		}
		return ent == "customer" || ent == "client" || strings.HasPrefix(code, "120") || strings.HasPrefix(code, "ar")
	case AgingPayable:
		if acc.Type != AccountLiability {
			return false
		}
		return ent == "vendor" || ent == "supplier" || strings.HasPrefix(code, "320") || strings.HasPrefix(code, "ap")
	default:
		return false
	}
}
