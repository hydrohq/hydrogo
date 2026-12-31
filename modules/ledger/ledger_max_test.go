package ledger

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStatementsAndServiceGuardsMax(t *testing.T) {
	if got := FormatMinorExact(12345); got != "123.45" {
		t.Fatalf("FormatMinorExact(12345) = %q", got)
	}
	if got := FormatMinorExact(-50); got != "-0.50" {
		t.Fatalf("FormatMinorExact(-50) = %q", got)
	}
	if k, err := ParseAgingKind(" AR "); err != nil || k != AgingReceivable {
		t.Fatalf("ParseAgingKind(AR) = %q err=%v", k, err)
	}
	if k, err := ParseAgingKind("ap"); err != nil || k != AgingPayable {
		t.Fatalf("ParseAgingKind(ap) = %q err=%v", k, err)
	}
	if _, err := ParseAgingKind("invalid"); !errors.Is(err, ErrInvalidAgingKind) {
		t.Fatalf("expected ErrInvalidAgingKind, got %v", err)
	}

	if !IsAgingAccount(AgingReceivable, Account{Type: AccountAsset, Code: "120.01"}) {
		t.Fatal("expected 120.01 asset to be AR")
	}
	if !IsAgingAccount(AgingPayable, Account{Type: AccountLiability, EntityType: "vendor"}) {
		t.Fatal("expected vendor liability to be AP")
	}
	if IsAgingAccount(AgingReceivable, Account{Type: AccountLiability, Code: "120.01"}) {
		t.Fatal("liability must not be AR")
	}
	if IsAgingAccount("other", Account{}) {
		t.Fatal("unknown aging kind must be false")
	}

	fixedNow := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	svc := Service{Now: func() time.Time { return fixedNow }}
	ctx := context.Background()

	if _, err := svc.parseAsOf(""); err != nil {
		t.Fatalf("parseAsOf empty: %v", err)
	}
	if got, err := svc.parseAsOf("2026-06-01"); err != nil || got.Year() != 2026 || got.Day() != 1 {
		t.Fatalf("parseAsOf date: %v err=%v", got, err)
	}
	if _, err := svc.parseAsOf("2026-06-01T12:00:00Z"); err != nil {
		t.Fatalf("parseAsOf rfc3339: %v", err)
	}
	if _, err := svc.parseAsOf("not-a-date"); err == nil {
		t.Fatal("expected parseAsOf error")
	}

	// Nil repository guards across all service methods.
	if _, err := svc.ListAccounts(ctx); err == nil {
		t.Fatal("expected ListAccounts nil repo error")
	}
	if _, err := svc.GetAccount(ctx, "a1"); err == nil {
		t.Fatal("expected GetAccount nil repo error")
	}
	if _, err := svc.GetJournal(ctx, "j1"); err == nil {
		t.Fatal("expected GetJournal nil repo error")
	}
	if _, err := svc.GetBalance(ctx, "a1"); err == nil {
		t.Fatal("expected GetBalance nil repo error")
	}
	if _, err := svc.TrialBalance(ctx, "2026-06-01", "USD"); !errors.Is(err, ErrReportNotEnabled) {
		t.Fatalf("expected ErrReportNotEnabled, got %v", err)
	}
	if _, err := svc.AgingReport(ctx, AgingReceivable, "2026-06-01", "USD"); !errors.Is(err, ErrReportNotEnabled) {
		t.Fatalf("expected ErrReportNotEnabled on AgingReport, got %v", err)
	}
}
