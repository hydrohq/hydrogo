package contract

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/collections"
	colstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/ledger"
	ledgerstore "github.com/hydrohq/hydrogo/modules/ledger/repository/sqlstore"
)

func openInvariantsSQLite(t *testing.T, name string) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatalf("open sqlite %s: %v", name, err)
	}
	// Keep one SQLite connection so concurrent goroutines test Go-level races,
	// transaction isolation, idempotency, and sequence locking without flaky
	// SQLITE_BUSY file-lock contention across OS runners.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return db
}

func TestExhaustiveInvariants_ConcurrentLedgerDoubleEntryAndReversal(t *testing.T) {
	db := openInvariantsSQLite(t, "ledger-invariants.sqlite")
	scope, err := tenant.NewScope("ten_ledger_inv", "ledger-inv")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)
	svc := ledger.Service{
		Repository: ledgerstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true},
	}

	cash, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "100", Name: "Cash", Type: ledger.AccountAsset, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}
	ar, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "120", Name: "Accounts Receivable", Type: ledger.AccountAsset, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "600", Name: "Revenue", Type: ledger.AccountRevenue, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}

	const count = 20
	type postedResult struct {
		journal ledger.Journal
		amount  int64
		err     error
	}
	results := make([]postedResult, count)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			amt := int64(1001 + i*37)
			debitAcc := cash.ID
			if i%2 == 1 {
				debitAcc = ar.ID
			}
			j, _, err := svc.PostJournal(ctx, ledger.PostJournalInput{
				Currency:      "TRY",
				ReferenceType: "invoice",
				ReferenceID:   fmt.Sprintf("inv-%03d", i),
				Memo:          fmt.Sprintf("Concurrent post %d", i),
				Lines: []ledger.JournalLineInput{
					{AccountID: debitAcc, DebitMinor: amt},
					{AccountID: rev.ID, CreditMinor: amt},
				},
			})
			results[i] = postedResult{journal: j, amount: amt, err: err}
		}(i)
	}
	close(start)
	wg.Wait()

	var expectCash, expectAR, expectRev int64
	for i, r := range results {
		if r.err != nil {
			t.Fatalf("post %d failed: %v", i, r.err)
		}
		var dSum, cSum int64
		for _, ln := range r.journal.Lines {
			dSum += ln.DebitMinor
			cSum += ln.CreditMinor
		}
		if dSum != cSum || dSum != r.amount {
			t.Fatalf("journal %d unbalanced: debit=%d credit=%d want=%d", i, dSum, cSum, r.amount)
		}
		if i%2 == 0 {
			expectCash += r.amount
		} else {
			expectAR += r.amount
		}
		expectRev += r.amount
	}

	// Reverse 5 posted journals and subtract exact minor-unit amounts.
	for i := 0; i < 5; i++ {
		revJ, err := svc.ReverseJournal(ctx, results[i].journal.ID, "usr_inv", fmt.Sprintf("reversal %d", i))
		if err != nil {
			t.Fatalf("reverse %d failed: %v", i, err)
		}
		if revJ.ReversesID != results[i].journal.ID {
			t.Fatalf("reversal %d links to %q, want %q", i, revJ.ReversesID, results[i].journal.ID)
		}
		if i%2 == 0 {
			expectCash -= results[i].amount
		} else {
			expectAR -= results[i].amount
		}
		expectRev -= results[i].amount
	}

	balCash, err := svc.GetBalance(ctx, cash.ID)
	if err != nil {
		t.Fatal(err)
	}
	balAR, err := svc.GetBalance(ctx, ar.ID)
	if err != nil {
		t.Fatal(err)
	}
	balRev, err := svc.GetBalance(ctx, rev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balCash.BalanceMinor != expectCash || balAR.BalanceMinor != expectAR || balRev.BalanceMinor != expectRev {
		t.Fatalf("balance drift: cash=%d(want %d) ar=%d(want %d) rev=%d(want %d)",
			balCash.BalanceMinor, expectCash, balAR.BalanceMinor, expectAR, balRev.BalanceMinor, expectRev)
	}
	totalDebits := balCash.DebitTotalMinor + balAR.DebitTotalMinor + balRev.DebitTotalMinor
	totalCredits := balCash.CreditTotalMinor + balAR.CreditTotalMinor + balRev.CreditTotalMinor
	if totalDebits != totalCredits {
		t.Fatalf("trial balance mismatch: debits=%d credits=%d", totalDebits, totalCredits)
	}
}

func TestExhaustiveInvariants_ConcurrentLedgerIdempotencyStorm(t *testing.T) {
	db := openInvariantsSQLite(t, "ledger-idem.sqlite")
	scope, err := tenant.NewScope("ten_ledger_idem", "ledger-idem")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)
	svc := ledger.Service{
		Repository: ledgerstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true},
	}

	cash, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "100", Name: "Cash", Type: ledger.AccountAsset, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "600", Name: "Revenue", Type: ledger.AccountRevenue, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}

	const storm = 10
	const amount = int64(4299)
	const idemKey = "idem-storm-journal-001"
	fixedAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	ids := make([]string, storm)
	errs := make([]error, storm)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < storm; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			j, _, err := svc.PostJournal(ctx, ledger.PostJournalInput{
				PostedAt:       fixedAt,
				Currency:       "TRY",
				IdempotencyKey: idemKey,
				ReferenceType:  "payment",
				ReferenceID:    "pay-1",
				Memo:           "Idempotent payment",
				Lines: []ledger.JournalLineInput{
					{AccountID: cash.ID, DebitMinor: amount},
					{AccountID: rev.ID, CreditMinor: amount},
				},
			})
			ids[i] = j.ID
			errs[i] = err
		}(i)
	}
	close(start)
	wg.Wait()

	for i := 0; i < storm; i++ {
		if errs[i] != nil {
			t.Fatalf("storm call %d failed: %v", i, errs[i])
		}
		if ids[i] == "" || ids[i] != ids[0] {
			t.Fatalf("storm call %d returned journal ID %q, want %q", i, ids[i], ids[0])
		}
	}

	bal, err := svc.GetBalance(ctx, cash.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bal.BalanceMinor != amount {
		t.Fatalf("expected exactly 1 journal posted (%d), got balance %d", amount, bal.BalanceMinor)
	}

	// Reusing the same key with a different payload must fail with conflict.
	_, _, err = svc.PostJournal(ctx, ledger.PostJournalInput{
		PostedAt:       fixedAt,
		Currency:       "TRY",
		IdempotencyKey: idemKey,
		ReferenceType:  "payment",
		ReferenceID:    "pay-1",
		Memo:           "Idempotent payment",
		Lines: []ledger.JournalLineInput{
			{AccountID: cash.ID, DebitMinor: amount + 1},
			{AccountID: rev.ID, CreditMinor: amount + 1},
		},
	})
	if !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict for mismatched payload, got %v", err)
	}

	balAfter, err := svc.GetBalance(ctx, cash.ID)
	if err != nil || balAfter.BalanceMinor != amount {
		t.Fatalf("balance mutated after rejected conflict: got %d err=%v", balAfter.BalanceMinor, err)
	}
}

func TestExhaustiveInvariants_ConcurrentSequenceGapFreeUniqueness(t *testing.T) {
	db := openInvariantsSQLite(t, "sequence-inv.sqlite")
	scope, err := tenant.NewScope("ten_seq_inv", "seq-inv")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)
	svc := collections.Service{
		Repository: colstore.Store{DB: db, Pool: db, Dialect: database.SQLite, RequireTenantScope: true},
	}

	schema := collections.Schema{
		ID:    "seq_invoices",
		Label: "Sequenced Invoices",
		Fields: []collections.Field{
			{
				ID:       "code",
				Label:    "Code",
				Kind:     collections.Text,
				Sequence: &collections.Sequence{Prefix: "INV-{yyyy}-", Pad: 5},
			},
			{
				ID:       "title",
				Label:    "Title",
				Kind:     collections.Text,
				Required: true,
			},
		},
	}
	if err := svc.CreateSchema(ctx, schema); err != nil {
		t.Fatalf("CreateSchema: %v", err)
	}

	const count = 20
	codes := make([]string, count)
	errs := make([]error, count)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			rec, err := svc.CreateRecord(ctx, "seq_invoices", map[string]any{
				"title": fmt.Sprintf("Invoice %d", i),
			})
			errs[i] = err
			if err == nil {
				code, _ := rec.Data["code"].(string)
				codes[i] = code
			}
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("CreateRecord %d failed: %v", i, err)
		}
	}
	sort.Strings(codes)
	year := time.Now().UTC().Format("2006")
	for i := 0; i < count; i++ {
		want := fmt.Sprintf("INV-%s-%05d", year, i+1)
		if codes[i] != want {
			t.Fatalf("sequence gap or duplicate at index %d: got %q, want %q (all=%v)", i, codes[i], want, codes)
		}
	}
}

func TestExhaustiveInvariants_AuditHashChainUnderBurstWrites(t *testing.T) {
	prevChain := auditstore.ChainEnabled()
	auditstore.SetChain(true)
	t.Cleanup(func() { auditstore.SetChain(prevChain) })

	db := openInvariantsSQLite(t, "audit-chain-inv.sqlite")
	scope, err := tenant.NewScope("ten_audit_inv", "audit-inv")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(context.Background(), scope)
	store := auditstore.Store{Dialect: database.SQLite, RequireTenantScope: true}
	txr := database.NewTransactor(db)

	const count = 25
	errs := make([]error, count)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = txr.Within(ctx, func(tx database.Executor) error {
				return store.Record(ctx, tx, fmt.Sprintf("evt-inv-%03d", i), "content.updated", fmt.Sprintf("rec-%03d", i))
			})
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("audit write %d failed: %v", i, err)
		}
	}

	report, err := store.VerifyChain(ctx, db, scope.TenantID, nil)
	if err != nil {
		t.Fatalf("VerifyChain: %v", err)
	}
	if report.Links < count {
		t.Fatalf("expected at least %d chain links, got %d", count, report.Links)
	}
	if len(report.Problems) != 0 {
		t.Fatalf("audit hash chain broken: %v", report.Problems)
	}
}
