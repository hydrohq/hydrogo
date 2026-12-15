package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/ledger"
)

func openTestLedgerStore(t *testing.T, requireTenant bool) (ledger.Service, Store) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "ledger.sqlite"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	store := Store{DB: db, Dialect: database.SQLite, RequireTenantScope: requireTenant}
	return ledger.Service{Repository: store}, store
}

func TestStoreDoubleEntryLifecycleAndTenantIsolation(t *testing.T) {
	svc, store := openTestLedgerStore(t, true)
	t1Ctx := tenant.WithScope(context.Background(), tenant.Scope{TenantID: "ten_alpha", Slug: "alpha"})
	t2Ctx := tenant.WithScope(context.Background(), tenant.Scope{TenantID: "ten_beta", Slug: "beta"})

	// Fail closed when tenant scope missing.
	if _, err := svc.CreateAccount(context.Background(), ledger.CreateAccountInput{
		Code: "100", Name: "Cash", Type: ledger.AccountAsset, Currency: "TRY",
	}); err == nil {
		t.Fatal("expected error when tenant scope is required but missing")
	}

	cash, err := svc.CreateAccount(t1Ctx, ledger.CreateAccountInput{Code: "100", Name: "Main Cash", Type: ledger.AccountAsset, Currency: "TRY"})
	if err != nil {
		t.Fatalf("create cash: %v", err)
	}
	if _, err := svc.CreateAccount(t1Ctx, ledger.CreateAccountInput{Code: "100", Name: "Dup Cash", Type: ledger.AccountAsset, Currency: "TRY"}); !errors.Is(err, ledger.ErrDuplicateAccountCode) {
		t.Fatalf("expected ErrDuplicateAccountCode, got %v", err)
	}
	revAcc, err := svc.CreateAccount(t1Ctx, ledger.CreateAccountInput{Code: "600", Name: "Service Revenue", Type: ledger.AccountRevenue, Currency: "TRY"})
	if err != nil {
		t.Fatalf("create revenue: %v", err)
	}
	usdAcc, err := svc.CreateAccount(t1Ctx, ledger.CreateAccountInput{Code: "102", Name: "USD Bank", Type: ledger.AccountAsset, Currency: "USD"})
	if err != nil {
		t.Fatalf("create usd bank: %v", err)
	}

	// Same account code allowed in another tenant.
	betaCash, err := svc.CreateAccount(t2Ctx, ledger.CreateAccountInput{Code: "100", Name: "Beta Cash", Type: ledger.AccountAsset, Currency: "TRY"})
	if err != nil {
		t.Fatalf("create beta cash: %v", err)
	}
	if _, err := svc.GetAccount(t2Ctx, cash.ID); !errors.Is(err, ledger.ErrAccountNotFound) {
		t.Fatalf("expected tenant isolation on GetAccount, got %v", err)
	}

	// Mixed currency rejected.
	if _, _, err := svc.PostJournal(t1Ctx, ledger.PostJournalInput{
		Memo: "bad currency mix",
		Lines: []ledger.JournalLineInput{
			{AccountID: cash.ID, DebitMinor: 1000},
			{AccountID: usdAcc.ID, CreditMinor: 1000},
		},
	}); !errors.Is(err, ledger.ErrMixedCurrencies) {
		t.Fatalf("expected ErrMixedCurrencies, got %v", err)
	}

	// Cross-tenant account reference rejected.
	if _, _, err := svc.PostJournal(t1Ctx, ledger.PostJournalInput{
		Memo: "cross tenant",
		Lines: []ledger.JournalLineInput{
			{AccountID: cash.ID, DebitMinor: 500},
			{AccountID: betaCash.ID, CreditMinor: 500},
		},
	}); !errors.Is(err, ledger.ErrAccountNotFound) {
		t.Fatalf("expected ErrAccountNotFound for cross-tenant line, got %v", err)
	}

	today := time.Now().UTC().Truncate(24 * time.Hour)
	day := today.Add(10 * time.Hour)
	j1, created, err := svc.PostJournal(t1Ctx, ledger.PostJournalInput{
		PostedAt:       day,
		Currency:       "TRY",
		ReferenceType:  "session",
		ReferenceID:    "ses_1",
		IdempotencyKey: "k-1",
		Memo:           "Session fee cash collection",
		CreatedBy:      "usr_1",
		Lines: []ledger.JournalLineInput{
			{AccountID: cash.ID, DebitMinor: 150000},
			{AccountID: revAcc.ID, CreditMinor: 150000},
		},
	})
	if err != nil || !created || len(j1.Lines) != 2 {
		t.Fatalf("post j1 failed: err=%v created=%v lines=%d", err, created, len(j1.Lines))
	}

	// Idempotent replay returns existing journal cleanly.
	j1Replay, created2, err := svc.PostJournal(t1Ctx, ledger.PostJournalInput{
		PostedAt:       day,
		Currency:       "TRY",
		ReferenceType:  "session",
		ReferenceID:    "ses_1",
		IdempotencyKey: "k-1",
		Memo:           "Session fee cash collection",
		CreatedBy:      "usr_1",
		Lines: []ledger.JournalLineInput{
			{AccountID: cash.ID, DebitMinor: 150000},
			{AccountID: revAcc.ID, CreditMinor: 150000},
		},
	})
	if err != nil || created2 || j1Replay.ID != j1.ID {
		t.Fatalf("expected idempotent replay, got id=%q created=%v err=%v", j1Replay.ID, created2, err)
	}

	// Payload mismatch on same idempotency key returns ErrIdempotencyConflict.
	if _, _, err := svc.PostJournal(t1Ctx, ledger.PostJournalInput{
		IdempotencyKey: "k-1",
		Memo:           "Different amount",
		Lines: []ledger.JournalLineInput{
			{AccountID: cash.ID, DebitMinor: 200000},
			{AccountID: revAcc.ID, CreditMinor: 200000},
		},
	}); !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}

	// Second entry on same day.
	_, _, err = svc.PostJournal(t1Ctx, ledger.PostJournalInput{
		PostedAt: day.Add(2 * time.Hour),
		Memo:     "Second collection",
		Lines: []ledger.JournalLineInput{
			{AccountID: cash.ID, DebitMinor: 50000},
			{AccountID: revAcc.ID, CreditMinor: 50000},
		},
	})
	if err != nil {
		t.Fatalf("post j2: %v", err)
	}

	bal, err := svc.GetBalance(t1Ctx, cash.ID)
	if err != nil || bal.BalanceMinor != 200000 || bal.DebitTotalMinor != 200000 {
		t.Fatalf("unexpected cash balance: %+v err=%v", bal, err)
	}

	// Reverse j1 concurrently to verify CAS single reversal guarantee.
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, revErr := svc.ReverseJournal(t1Ctx, j1.ID, "usr_2", "Customer refund")
			errs <- revErr
		}()
	}
	wg.Wait()
	close(errs)

	successes, conflicts := 0, 0
	for revErr := range errs {
		switch {
		case revErr == nil:
			successes++
		case errors.Is(revErr, ledger.ErrAlreadyReversed):
			conflicts++
		default:
			t.Fatalf("unexpected reverse error: %v", revErr)
		}
	}
	if successes != 1 || conflicts != 3 {
		t.Fatalf("expected 1 reverse success and 3 ErrAlreadyReversed, got ok=%d conflict=%d", successes, conflicts)
	}

	// After reversal of 150000, cash balance must equal 50000.
	balAfter, err := svc.GetBalance(t1Ctx, cash.ID)
	if err != nil || balAfter.BalanceMinor != 50000 {
		t.Fatalf("expected balance 50000 after reversal, got %+v err=%v", balAfter, err)
	}

	// Paginated statement check.
	page1, err := svc.GetStatement(t1Ctx, ledger.StatementQuery{AccountID: cash.ID, Limit: 2, Offset: 0})
	if err != nil || page1.TotalCount != 3 || len(page1.Entries) != 2 || !page1.HasMore {
		t.Fatalf("unexpected page1: %+v err=%v", page1, err)
	}
	page2, err := svc.GetStatement(t1Ctx, ledger.StatementQuery{AccountID: cash.ID, Limit: 2, Offset: 2})
	if err != nil || len(page2.Entries) != 1 || page2.HasMore || page2.Entries[0].BalanceAfterMinor != 50000 {
		t.Fatalf("unexpected page2: %+v err=%v", page2, err)
	}

	// Daily reconciliation.
	rec, err := svc.ReconcileDay(t1Ctx, cash.ID, today.Format("2006-01-02"))
	if err != nil || rec.OpeningBalanceMinor != 0 || rec.ClosingBalanceMinor != 50000 || rec.JournalCount != 3 {
		t.Fatalf("unexpected daily reconciliation: %+v err=%v", rec, err)
	}
	_ = store
}

func TestStoreRejectsReversingAReversalJournal(t *testing.T) {
	svc, _ := openTestLedgerStore(t, false)
	ctx := context.Background()
	cash, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "100", Name: "Cash", Type: ledger.AccountAsset, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "600", Name: "Revenue", Type: ledger.AccountRevenue, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	posted, _, err := svc.PostJournal(ctx, ledger.PostJournalInput{
		PostedAt: day,
		Memo:     "Sale",
		Lines: []ledger.JournalLineInput{
			{AccountID: cash.ID, DebitMinor: 10000},
			{AccountID: rev.ID, CreditMinor: 10000},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	reversal, err := svc.ReverseJournal(ctx, posted.ID, "usr_1", "refund")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReverseJournal(ctx, reversal.ID, "usr_1", "double reversal"); !errors.Is(err, ledger.ErrAlreadyReversed) {
		t.Fatalf("reverse of reversal error = %v, want ErrAlreadyReversed", err)
	}
	bal, err := svc.GetBalance(ctx, cash.ID)
	if err != nil || bal.BalanceMinor != 0 {
		t.Fatalf("balance changed by rejected double reversal: %+v err=%v", bal, err)
	}
	// Offset opening balance in SQL must still produce the same page balance.
	page, err := svc.GetStatement(ctx, ledger.StatementQuery{AccountID: cash.ID, Limit: 1, Offset: 1})
	if err != nil || len(page.Entries) != 1 || page.Entries[0].BalanceAfterMinor != 0 || page.OpeningBalanceMinor != 0 {
		t.Fatalf("statement page after offset = %+v err=%v", page, err)
	}
}
