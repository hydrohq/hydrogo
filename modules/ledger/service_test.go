package ledger

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

type stubRepo struct {
	createdAcc Account
	postedIn   PostJournalInput
	postedFP   string
	revID      string
	revActor   string
	revReason  string
	stmtQuery  StatementQuery
	recDay     time.Time
}

func (s *stubRepo) CreateAccount(_ context.Context, acc Account) (Account, error) {
	s.createdAcc = acc
	return acc, nil
}
func (s *stubRepo) GetAccount(_ context.Context, id string) (Account, error) {
	return Account{ID: id}, nil
}
func (s *stubRepo) ListAccounts(_ context.Context) ([]AccountSummary, error) {
	return nil, nil
}
func (s *stubRepo) PostJournal(_ context.Context, in PostJournalInput, fp string) (Journal, bool, error) {
	s.postedIn = in
	s.postedFP = fp
	return Journal{ID: "ljrn_1", Memo: in.Memo}, true, nil
}
func (s *stubRepo) GetJournal(_ context.Context, id string) (Journal, error) {
	return Journal{ID: id}, nil
}
func (s *stubRepo) ReverseJournal(_ context.Context, journalID, actorID, reason string, _ time.Time) (Journal, error) {
	s.revID = journalID
	s.revActor = actorID
	s.revReason = reason
	return Journal{ID: "ljrn_rev", ReversesID: journalID, Memo: reason}, nil
}
func (s *stubRepo) GetBalance(_ context.Context, accountID string) (AccountBalance, error) {
	return AccountBalance{Account: Account{ID: accountID}}, nil
}
func (s *stubRepo) GetStatement(_ context.Context, q StatementQuery) (StatementPage, error) {
	s.stmtQuery = q
	return StatementPage{Limit: q.Limit, Offset: q.Offset}, nil
}
func (s *stubRepo) ReconcileDay(_ context.Context, accountID string, dayStart time.Time) (DailyReconciliation, error) {
	s.recDay = dayStart
	return DailyReconciliation{Account: Account{ID: accountID}, Date: dayStart.Format("2006-01-02")}, nil
}

func TestValidateCreateAccountAndNormalBalance(t *testing.T) {
	if NormalBalanceMinor(AccountAsset, 1000, 250) != 750 {
		t.Fatalf("expected asset debit-normal balance 750")
	}
	if NormalBalanceMinor(AccountExpense, 400, 100) != 300 {
		t.Fatalf("expected expense debit-normal balance 300")
	}
	if NormalBalanceMinor(AccountLiability, 200, 900) != 700 {
		t.Fatalf("expected liability credit-normal balance 700")
	}
	if NormalBalanceMinor(AccountEquity, 0, 5000) != 5000 {
		t.Fatalf("expected equity credit-normal balance 5000")
	}
	if NormalBalanceMinor(AccountRevenue, 100, 1200) != 1100 {
		t.Fatalf("expected revenue credit-normal balance 1100")
	}

	if _, err := ValidateCreateAccount(CreateAccountInput{Code: " 100 ", Name: "Cash", Type: "ASSET", Currency: "try"}); err != nil {
		t.Fatalf("expected valid normalized account, got %v", err)
	}
	if _, err := ValidateCreateAccount(CreateAccountInput{Code: "!bad", Name: "Cash", Type: AccountAsset, Currency: "TRY"}); !errors.Is(err, ErrInvalidAccountCode) {
		t.Fatalf("expected ErrInvalidAccountCode, got %v", err)
	}
	if _, err := ValidateCreateAccount(CreateAccountInput{Code: "100", Name: "Cash", Type: "crypto", Currency: "TRY"}); !errors.Is(err, ErrInvalidAccountType) {
		t.Fatalf("expected ErrInvalidAccountType, got %v", err)
	}
	if _, err := ValidateCreateAccount(CreateAccountInput{Code: "100", Name: "Cash", Type: AccountAsset, Currency: "TL"}); !errors.Is(err, ErrInvalidCurrency) {
		t.Fatalf("expected ErrInvalidCurrency, got %v", err)
	}
	if _, err := ValidateCreateAccount(CreateAccountInput{Code: "100", Name: strings.Repeat("x", 256), Type: AccountAsset, Currency: "TRY"}); err == nil {
		t.Fatal("expected error for >255 char name")
	}
}

func TestValidatePostJournalAndOverflow(t *testing.T) {
	if _, err := ValidatePostJournal(PostJournalInput{
		Lines: []JournalLineInput{{AccountID: "a1", DebitMinor: 100}},
	}); !errors.Is(err, ErrTooFewLines) {
		t.Fatalf("expected ErrTooFewLines, got %v", err)
	}

	if _, err := ValidatePostJournal(PostJournalInput{
		Lines: []JournalLineInput{
			{AccountID: "a1", DebitMinor: 100, CreditMinor: 50},
			{AccountID: "a2", CreditMinor: 50},
		},
	}); !errors.Is(err, ErrInvalidAmount) {
		t.Fatalf("expected ErrInvalidAmount when both debit and credit set, got %v", err)
	}

	if _, err := ValidatePostJournal(PostJournalInput{
		Lines: []JournalLineInput{
			{AccountID: "a1", DebitMinor: 100},
			{AccountID: "a2", CreditMinor: 99},
		},
	}); !errors.Is(err, ErrUnbalancedJournal) {
		t.Fatalf("expected ErrUnbalancedJournal, got %v", err)
	}

	if _, err := ValidatePostJournal(PostJournalInput{
		Lines: []JournalLineInput{
			{AccountID: "a1", DebitMinor: math.MaxInt64 - 10},
			{AccountID: "a2", DebitMinor: 20},
			{AccountID: "a3", CreditMinor: 100},
		},
	}); !errors.Is(err, ErrOverflow) {
		t.Fatalf("expected ErrOverflow, got %v", err)
	}
}

func TestServiceBehavior(t *testing.T) {
	ctx := context.Background()
	fixed := time.Date(2026, 12, 14, 15, 30, 0, 0, time.UTC)

	emptySvc := Service{}
	if _, err := emptySvc.CreateAccount(ctx, CreateAccountInput{Code: "100", Name: "Cash", Type: AccountAsset, Currency: "TRY"}); err == nil {
		t.Fatal("expected error with nil repository")
	}

	repo := &stubRepo{}
	svc := Service{Repository: repo, Now: func() time.Time { return fixed }}

	acc, err := svc.CreateAccount(ctx, CreateAccountInput{Code: "100.01", Name: "Main Cash", Type: AccountAsset, Currency: "try"})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if !strings.HasPrefix(acc.ID, "lacc_") || acc.Currency != "TRY" || !acc.Active {
		t.Fatalf("unexpected account created: %+v", acc)
	}

	_, created, err := svc.PostJournal(ctx, PostJournalInput{
		Currency:      "try",
		ReferenceType: "invoice",
		ReferenceID:   "inv_1",
		Memo:          "Payment",
		Lines: []JournalLineInput{
			{AccountID: "a1", DebitMinor: 1250},
			{AccountID: "a2", CreditMinor: 1250},
		},
	})
	if err != nil || !created {
		t.Fatalf("PostJournal err=%v created=%v", err, created)
	}
	if repo.postedIn.PostedAt != fixed || repo.postedFP == "" {
		t.Fatalf("expected stamped PostedAt and non-empty fingerprint, got %+v fp=%q", repo.postedIn.PostedAt, repo.postedFP)
	}

	if _, err := svc.ReverseJournal(ctx, "j1", "u1", "   "); !errors.Is(err, ErrMemoRequired) {
		t.Fatalf("expected ErrMemoRequired, got %v", err)
	}
	rev, err := svc.ReverseJournal(ctx, " j1 ", " u1 ", " duplicate charge ")
	if err != nil || rev.ReversesID != "j1" || repo.revReason != "duplicate charge" {
		t.Fatalf("ReverseJournal unexpected: rev=%+v err=%v", rev, err)
	}

	page, err := svc.GetStatement(ctx, StatementQuery{AccountID: " a1 ", Limit: 500, Offset: -3})
	if err != nil || page.Limit != 50 || page.Offset != 0 {
		t.Fatalf("expected clamped limit/offset, got %+v err=%v", page, err)
	}

	if _, err := svc.ReconcileDay(ctx, "a1", "not-a-date"); err == nil {
		t.Fatal("expected error for invalid YYYY-MM-DD date")
	}
	rec, err := svc.ReconcileDay(ctx, "a1", "")
	if err != nil || rec.Date != "2026-12-14" {
		t.Fatalf("expected default UTC date 2026-12-14, got %+v err=%v", rec, err)
	}
}
