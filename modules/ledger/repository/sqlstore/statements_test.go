package sqlstore_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/ledger"
	"github.com/hydrohq/hydrogo/modules/ledger/repository/sqlstore"
	"github.com/hydrohq/hydrogo/modules/ledger/transport"
)

func TestTrialBalanceAndAgingStatementsExact(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, "file:ledger-statements?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	store := sqlstore.Store{DB: db, Dialect: database.SQLite}
	svc := ledger.Service{Repository: store}

	ar, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "120.01", Name: "Customer Acme", Type: ledger.AccountAsset, Currency: "TRY", EntityType: "customer", EntityID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	ap, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "320.01", Name: "Vendor Sup", Type: ledger.AccountLiability, Currency: "TRY", EntityType: "vendor", EntityID: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "600.01", Name: "Sales", Type: ledger.AccountRevenue, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}
	exp, err := svc.CreateAccount(ctx, ledger.CreateAccountInput{Code: "770.01", Name: "Expense", Type: ledger.AccountExpense, Currency: "TRY"})
	if err != nil {
		t.Fatal(err)
	}

	asOf := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	post := func(daysAgo int, memo, dAcc, cAcc string, amt int64) {
		t.Helper()
		_, _, err := svc.PostJournal(ctx, ledger.PostJournalInput{
			PostedAt: asOf.AddDate(0, 0, -daysAgo),
			Memo:     memo,
			Lines: []ledger.JournalLineInput{
				{AccountID: dAcc, DebitMinor: amt},
				{AccountID: cAcc, CreditMinor: amt},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	post(5, "INV-1", ar.ID, rev.ID, 10050)   // 0-30d: 100.50
	post(45, "INV-2", ar.ID, rev.ID, 20025)  // 31-60d: 200.25
	post(75, "INV-3", ar.ID, rev.ID, 30000)  // 61-90d: 300.00
	post(110, "INV-4", ar.ID, rev.ID, 40000) // >90d: 400.00
	post(10, "BILL-1", exp.ID, ap.ID, 15000) // AP 0-30d: 150.00

	tb, err := svc.TrialBalance(ctx, "2026-12-25", "TRY")
	if err != nil {
		t.Fatal(err)
	}
	if !tb.Balanced || tb.DiscrepancyMinor != 0 || tb.TotalDebitMinor != tb.TotalCreditMinor {
		t.Fatalf("trial balance not balanced: %+v", tb)
	}
	if tb.TotalDebitDecimal != "1150.75" || tb.TotalCreditDecimal != "1150.75" {
		t.Fatalf("unexpected totals: %s / %s", tb.TotalDebitDecimal, tb.TotalCreditDecimal)
	}

	arAging, err := svc.AgingReport(ctx, ledger.AgingReceivable, "2026-12-25", "TRY")
	if err != nil {
		t.Fatal(err)
	}
	if len(arAging.Rows) != 1 {
		t.Fatalf("expected 1 AR row, got %d", len(arAging.Rows))
	}
	r := arAging.Rows[0]
	if r.Current0To30Minor != 10050 || r.Days31To60Minor != 20025 || r.Days61To90Minor != 30000 || r.DaysOver90Minor != 40000 || r.TotalMinor != 100075 {
		t.Fatalf("unexpected AR aging buckets: %+v", r)
	}

	apAging, err := svc.AgingReport(ctx, ledger.AgingPayable, "2026-12-25", "TRY")
	if err != nil {
		t.Fatal(err)
	}
	if len(apAging.Rows) != 1 || apAging.GrandTotalDecimal != "150.00" {
		t.Fatalf("unexpected AP aging: %+v", apAging)
	}

	// HTTP JSON + CSV checks
	h := transport.Handler{Service: svc}
	mux := http.NewServeMux()
	for _, rt := range h.Routes() {
		mux.Handle(rt.Pattern, rt.Handler)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/ledger/reports/trial-balance?as_of=2026-12-25&format=csv", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "text/csv") || !strings.Contains(w.Body.String(), "1150.75") {
		t.Fatalf("CSV trial balance failed: %d %s %s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/api/v1/admin/ledger/reports/aging?kind=ar&as_of=2026-12-25&format=csv", nil))
	if w2.Code != http.StatusOK || !strings.Contains(w2.Body.String(), "1000.75") {
		t.Fatalf("CSV aging failed: %d %s", w2.Code, w2.Body.String())
	}
}
