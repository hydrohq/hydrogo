package sqlstore

import (
	"context"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/modules/ledger"
)

func TestTrialBalanceExcludesFutureJournalsAndAgingNetsCredits(t *testing.T) {
	svc, store := openTestLedgerStore(t, true)
	ctx := tenant.WithScope(context.Background(), tenant.Scope{TenantID: "ten_alpha", Slug: "alpha"})

	ar, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{
		Code: "1200", Name: "AR", Type: ledger.AccountAsset, Currency: "USD",
		EntityType: "customer", EntityID: "c1",
	})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{
		Code: "4000", Name: "Revenue", Type: ledger.AccountRevenue, Currency: "USD",
	})
	if err != nil {
		t.Fatal(err)
	}

	day1 := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 2, 20, 0, 0, 0, 0, time.UTC)

	if _, _, err := svc.PostJournal(ctx, ledger.PostJournalInput{
		Currency: "USD", Memo: "Invoice 1", PostedAt: day1,
		Lines: []ledger.JournalLineInput{
			{AccountID: ar.ID, DebitMinor: 10000},
			{AccountID: rev.ID, CreditMinor: 10000},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PostJournal(ctx, ledger.PostJournalInput{
		Currency: "USD", Memo: "Payment 1", PostedAt: day2,
		Lines: []ledger.JournalLineInput{
			{AccountID: rev.ID, DebitMinor: 10000},
			{AccountID: ar.ID, CreditMinor: 10000},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// TrialBalance as of Jan 31 must EXCLUDE Feb 20 payment.
	tb, err := store.TrialBalance(ctx, time.Date(2026, 1, 31, 23, 59, 59, 0, time.UTC), "USD")
	if err != nil {
		t.Fatal(err)
	}
	if tb.TotalDebitMinor != 10000 || tb.TotalCreditMinor != 10000 {
		t.Fatalf("expected 10000/10000 as of Jan 31, got %d/%d", tb.TotalDebitMinor, tb.TotalCreditMinor)
	}

	// AgingReport as of Mar 1 must net out settled AR (0 rows).
	aging, err := store.AgingReport(ctx, ledger.AgingReceivable, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), "USD")
	if err != nil {
		t.Fatal(err)
	}
	if len(aging.Rows) != 0 {
		t.Fatalf("expected settled AR to disappear from aging report, got %+v", aging.Rows)
	}
}
