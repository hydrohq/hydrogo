package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/ledger"
)

func TestLedgerStoreListAccountsAndGetJournalMax(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "ledger_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	scope, err := tenant.NewScope("lg-t1", "lg-t1")
	if err != nil {
		t.Fatal(err)
	}
	sctx := tenant.WithScope(ctx, scope)
	store := Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	now := time.Now().UTC()

	a1, err := store.CreateAccount(sctx, ledger.Account{
		ID: "a1", Code: "100", Name: "Cash", Type: ledger.AccountAsset, Currency: "USD", Active: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("CreateAccount a1: %v", err)
	}
	a2, err := store.CreateAccount(sctx, ledger.Account{
		ID: "a2", Code: "400", Name: "Revenue", Type: ledger.AccountRevenue, Currency: "USD", Active: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("CreateAccount a2: %v", err)
	}

	summaries, err := store.ListAccounts(sctx)
	if err != nil || len(summaries) != 2 {
		t.Fatalf("ListAccounts: len=%d err=%v", len(summaries), err)
	}

	jIn := ledger.PostJournalInput{
		IdempotencyKey: "idem-max-1",
		ReferenceType:  "order",
		ReferenceID:    "ord-1",
		Memo:           "Test sale",
		Currency:       "USD",
		PostedAt:       now,
		Lines: []ledger.JournalLineInput{
			{AccountID: a1.ID, DebitMinor: 5000},
			{AccountID: a2.ID, CreditMinor: 5000},
		},
	}
	posted, created, err := store.PostJournal(sctx, jIn, ledger.ComputeJournalFingerprint(jIn))
	if err != nil || !created {
		t.Fatalf("PostJournal: created=%v err=%v", created, err)
	}
	fetched, err := store.GetJournal(sctx, posted.ID)
	if err != nil || fetched.ID != posted.ID || len(fetched.Lines) != 2 {
		t.Fatalf("GetJournal: %+v err=%v", fetched, err)
	}
}
