// Package ledger implements an opt-in double-entry general ledger and
// customer/cash-register account balance primitive using exact integer minor units.
package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

type AccountType string

const (
	AccountAsset     AccountType = "asset"
	AccountLiability AccountType = "liability"
	AccountEquity    AccountType = "equity"
	AccountRevenue   AccountType = "revenue"
	AccountExpense   AccountType = "expense"
)

var (
	accountCodePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	currencyPattern    = regexp.MustCompile(`^[A-Z]{3,4}$`)

	ErrInvalidAccountType   = errors.New("ledger: account type must be asset, liability, equity, revenue, or expense")
	ErrInvalidAccountCode   = errors.New("ledger: invalid account code")
	ErrInvalidCurrency      = errors.New("ledger: currency must be a 3-letter ISO code (e.g. TRY, USD)")
	ErrMixedCurrencies      = errors.New("ledger: all journal lines must belong to accounts with the same currency")
	ErrUnbalancedJournal    = errors.New("ledger: journal debits and credits must balance")
	ErrTooFewLines          = errors.New("ledger: journal requires at least 2 lines")
	ErrInvalidAmount        = errors.New("ledger: line must have exactly one positive debit_minor or credit_minor")
	ErrOverflow             = errors.New("ledger: amount sum overflows int64")
	ErrAccountNotFound      = errors.New("ledger: account not found")
	ErrAccountInactive      = errors.New("ledger: account is inactive")
	ErrDuplicateAccountCode = errors.New("ledger: account code already exists")
	ErrJournalNotFound      = errors.New("ledger: journal not found")
	ErrAlreadyReversed      = errors.New("ledger: journal has already been reversed")
	ErrIdempotencyConflict  = errors.New("ledger: idempotency key reused with a different journal payload")
	ErrMemoRequired         = errors.New("ledger: reversal reason/memo is required")
)

func IsValidAccountType(t AccountType) bool {
	switch t {
	case AccountAsset, AccountLiability, AccountEquity, AccountRevenue, AccountExpense:
		return true
	default:
		return false
	}
}

// NormalBalanceMinor computes signed account balance under normal accounting sign:
// asset and expense accounts are debit-normal (debit - credit);
// liability, equity, and revenue accounts are credit-normal (credit - debit).
func NormalBalanceMinor(t AccountType, debitMinor, creditMinor int64) int64 {
	switch t {
	case AccountAsset, AccountExpense:
		return debitMinor - creditMinor
	default:
		return creditMinor - debitMinor
	}
}

type Account struct {
	ID         string      `json:"id"`
	TenantID   string      `json:"tenant_id,omitempty"`
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	Type       AccountType `json:"type"`
	Currency   string      `json:"currency"`
	EntityType string      `json:"entity_type,omitempty"`
	EntityID   string      `json:"entity_id,omitempty"`
	Active     bool        `json:"active"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
}

type AccountSummary struct {
	Account
	DebitTotalMinor  int64 `json:"debit_total_minor"`
	CreditTotalMinor int64 `json:"credit_total_minor"`
	BalanceMinor     int64 `json:"balance_minor"`
}

type CreateAccountInput struct {
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	Type       AccountType `json:"type"`
	Currency   string      `json:"currency"`
	EntityType string      `json:"entity_type,omitempty"`
	EntityID   string      `json:"entity_id,omitempty"`
}

type Journal struct {
	ID            string        `json:"id"`
	TenantID      string        `json:"tenant_id,omitempty"`
	PostedAt      time.Time     `json:"posted_at"`
	ReferenceType string        `json:"reference_type,omitempty"`
	ReferenceID   string        `json:"reference_id,omitempty"`
	Memo          string        `json:"memo"`
	ReversedBy    string        `json:"reversed_by,omitempty"`
	ReversesID    string        `json:"reverses_id,omitempty"`
	CreatedBy     string        `json:"created_by,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	Lines         []JournalLine `json:"lines,omitempty"`
}

type JournalLine struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id,omitempty"`
	JournalID   string    `json:"journal_id"`
	AccountID   string    `json:"account_id"`
	DebitMinor  int64     `json:"debit_minor"`
	CreditMinor int64     `json:"credit_minor"`
	Memo        string    `json:"memo,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type JournalLineInput struct {
	AccountID   string `json:"account_id"`
	DebitMinor  int64  `json:"debit_minor"`
	CreditMinor int64  `json:"credit_minor"`
	Memo        string `json:"memo,omitempty"`
}

type PostJournalInput struct {
	PostedAt       time.Time          `json:"posted_at,omitempty"`
	Currency       string             `json:"currency,omitempty"`
	ReferenceType  string             `json:"reference_type,omitempty"`
	ReferenceID    string             `json:"reference_id,omitempty"`
	IdempotencyKey string             `json:"idempotency_key,omitempty"`
	Memo           string             `json:"memo"`
	CreatedBy      string             `json:"created_by,omitempty"`
	Lines          []JournalLineInput `json:"lines"`
}

type AccountBalance struct {
	Account          Account `json:"account"`
	DebitTotalMinor  int64   `json:"debit_total_minor"`
	CreditTotalMinor int64   `json:"credit_total_minor"`
	BalanceMinor     int64   `json:"balance_minor"`
}

type StatementEntry struct {
	LineID            string    `json:"line_id"`
	JournalID         string    `json:"journal_id"`
	PostedAt          time.Time `json:"posted_at"`
	ReferenceType     string    `json:"reference_type,omitempty"`
	ReferenceID       string    `json:"reference_id,omitempty"`
	JournalMemo       string    `json:"journal_memo"`
	LineMemo          string    `json:"line_memo,omitempty"`
	ReversedBy        string    `json:"reversed_by,omitempty"`
	ReversesID        string    `json:"reverses_id,omitempty"`
	DebitMinor        int64     `json:"debit_minor"`
	CreditMinor       int64     `json:"credit_minor"`
	BalanceAfterMinor int64     `json:"balance_after_minor"`
}

type StatementQuery struct {
	AccountID string
	From      *time.Time
	To        *time.Time
	Limit     int
	Offset    int
}

type StatementPage struct {
	Account             Account          `json:"account"`
	OpeningBalanceMinor int64            `json:"opening_balance_minor"`
	Entries             []StatementEntry `json:"entries"`
	TotalCount          int              `json:"total_count"`
	Limit               int              `json:"limit"`
	Offset              int              `json:"offset"`
	HasMore             bool             `json:"has_more"`
}

type DailyReconciliation struct {
	Account             Account `json:"account"`
	Date                string  `json:"date"`
	OpeningBalanceMinor int64   `json:"opening_balance_minor"`
	DayDebitMinor       int64   `json:"day_debit_minor"`
	DayCreditMinor      int64   `json:"day_credit_minor"`
	ClosingBalanceMinor int64   `json:"closing_balance_minor"`
	JournalCount        int     `json:"journal_count"`
}

type Repository interface {
	CreateAccount(ctx context.Context, acc Account) (Account, error)
	GetAccount(ctx context.Context, id string) (Account, error)
	ListAccounts(ctx context.Context) ([]AccountSummary, error)
	PostJournal(ctx context.Context, in PostJournalInput, fingerprint string) (Journal, bool, error)
	GetJournal(ctx context.Context, id string) (Journal, error)
	ReverseJournal(ctx context.Context, journalID, actorID, reason string, now time.Time) (Journal, error)
	GetBalance(ctx context.Context, accountID string) (AccountBalance, error)
	GetStatement(ctx context.Context, q StatementQuery) (StatementPage, error)
	ReconcileDay(ctx context.Context, accountID string, dayStart time.Time) (DailyReconciliation, error)
}

func AddInt64Checked(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, ErrOverflow
	}
	if b < 0 && a < math.MinInt64-b {
		return 0, ErrOverflow
	}
	return a + b, nil
}

func ComputeJournalFingerprint(in PostJournalInput) string {
	h := sha256.New()
	posted := ""
	if !in.PostedAt.IsZero() {
		posted = in.PostedAt.UTC().Format(time.RFC3339Nano)
	}
	_, _ = fmt.Fprintf(h, "%s|%s|%s|%s|%s\n",
		strings.ToUpper(strings.TrimSpace(in.Currency)),
		strings.TrimSpace(in.ReferenceType),
		strings.TrimSpace(in.ReferenceID),
		strings.TrimSpace(in.Memo),
		posted,
	)
	for _, line := range in.Lines {
		_, _ = fmt.Fprintf(h, "%s:%d:%d:%s\n",
			strings.TrimSpace(line.AccountID),
			line.DebitMinor,
			line.CreditMinor,
			strings.TrimSpace(line.Memo),
		)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func ValidateCreateAccount(in CreateAccountInput) (CreateAccountInput, error) {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Type = AccountType(strings.ToLower(strings.TrimSpace(string(in.Type))))
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	in.EntityType = strings.TrimSpace(in.EntityType)
	in.EntityID = strings.TrimSpace(in.EntityID)

	if !accountCodePattern.MatchString(in.Code) {
		return CreateAccountInput{}, ErrInvalidAccountCode
	}
	if in.Name == "" || len(in.Name) > 255 {
		return CreateAccountInput{}, errors.New("ledger: account name is required (max 255 chars)")
	}
	if !IsValidAccountType(in.Type) {
		return CreateAccountInput{}, ErrInvalidAccountType
	}
	if !currencyPattern.MatchString(in.Currency) {
		return CreateAccountInput{}, ErrInvalidCurrency
	}
	return in, nil
}

func ValidatePostJournal(in PostJournalInput) (PostJournalInput, error) {
	if len(in.Lines) < 2 {
		return PostJournalInput{}, ErrTooFewLines
	}
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency != "" && !currencyPattern.MatchString(in.Currency) {
		return PostJournalInput{}, ErrInvalidCurrency
	}
	in.ReferenceType = strings.TrimSpace(in.ReferenceType)
	in.ReferenceID = strings.TrimSpace(in.ReferenceID)
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	in.Memo = strings.TrimSpace(in.Memo)
	in.CreatedBy = strings.TrimSpace(in.CreatedBy)

	var debitSum, creditSum int64
	lines := make([]JournalLineInput, len(in.Lines))
	for i, line := range in.Lines {
		line.AccountID = strings.TrimSpace(line.AccountID)
		line.Memo = strings.TrimSpace(line.Memo)
		if line.AccountID == "" {
			return PostJournalInput{}, ErrAccountNotFound
		}
		if line.DebitMinor < 0 || line.CreditMinor < 0 ||
			(line.DebitMinor > 0 && line.CreditMinor > 0) ||
			(line.DebitMinor == 0 && line.CreditMinor == 0) {
			return PostJournalInput{}, ErrInvalidAmount
		}
		var err error
		debitSum, err = AddInt64Checked(debitSum, line.DebitMinor)
		if err != nil {
			return PostJournalInput{}, err
		}
		creditSum, err = AddInt64Checked(creditSum, line.CreditMinor)
		if err != nil {
			return PostJournalInput{}, err
		}
		lines[i] = line
	}
	if debitSum != creditSum || debitSum == 0 {
		return PostJournalInput{}, ErrUnbalancedJournal
	}
	in.Lines = lines
	return in, nil
}
