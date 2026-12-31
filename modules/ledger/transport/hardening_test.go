package transport

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/modules/ledger"
)

func TestLedgerTransportReportsBalancesAndErrorBranches(t *testing.T) {
	mux, _, _ := setupLedgerHTTPMux(t)
	ten := "ten_hardening"

	// Create accounts (USD receivable + revenue + invalid type).
	badAcc := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/accounts", ten, ledger.CreateAccountInput{
		Code: "100", Name: "Bad", Type: ledger.AccountType("bogus"), Currency: "USD",
	}, nil)
	if badAcc.Code != http.StatusBadRequest {
		t.Fatalf("bad account type status=%d, want 400", badAcc.Code)
	}

	arRes := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/accounts", ten, ledger.CreateAccountInput{
		Code: "120.01", Name: "=Formula AR", Type: ledger.AccountAsset, Currency: "USD",
		EntityType: "customer", EntityID: "cust_1",
	}, nil)
	if arRes.Code != http.StatusCreated {
		t.Fatalf("create AR status=%d: %s", arRes.Code, arRes.Body.String())
	}
	var arEnv struct {
		Data struct {
			Account ledger.Account `json:"account"`
		} `json:"data"`
	}
	_ = json.Unmarshal(arRes.Body.Bytes(), &arEnv)
	arID := arEnv.Data.Account.ID

	revRes := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/accounts", ten, ledger.CreateAccountInput{
		Code: "600.01", Name: "Sales", Type: ledger.AccountRevenue, Currency: "USD",
	}, nil)
	if revRes.Code != http.StatusCreated {
		t.Fatalf("create revenue status=%d: %s", revRes.Code, revRes.Body.String())
	}
	var revEnv struct {
		Data struct {
			Account ledger.Account `json:"account"`
		} `json:"data"`
	}
	_ = json.Unmarshal(revRes.Body.Bytes(), &revEnv)
	revID := revEnv.Data.Account.ID

	// List accounts.
	listRes := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/accounts", ten, nil, nil)
	if listRes.Code != http.StatusOK || !strings.Contains(listRes.Body.String(), arID) {
		t.Fatalf("list accounts status=%d body=%s", listRes.Code, listRes.Body.String())
	}

	// Unbalanced journal returns 400.
	unbal := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals", ten, ledger.PostJournalInput{
		Memo: "Bad",
		Lines: []ledger.JournalLineInput{
			{AccountID: arID, DebitMinor: 500},
			{AccountID: revID, CreditMinor: 400},
		},
	}, nil)
	if unbal.Code != http.StatusBadRequest {
		t.Fatalf("unbalanced journal status=%d, want 400", unbal.Code)
	}

	// Balanced journal post + get.
	postRes := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals", ten, ledger.PostJournalInput{
		Memo: "Invoice 1",
		Lines: []ledger.JournalLineInput{
			{AccountID: arID, DebitMinor: 12000},
			{AccountID: revID, CreditMinor: 12000},
		},
	}, nil)
	if postRes.Code != http.StatusCreated {
		t.Fatalf("post journal status=%d: %s", postRes.Code, postRes.Body.String())
	}
	var jEnv struct {
		Data struct {
			Journal ledger.Journal `json:"journal"`
		} `json:"data"`
	}
	_ = json.Unmarshal(postRes.Body.Bytes(), &jEnv)

	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/journals/"+jEnv.Data.Journal.ID, ten, nil, nil); r.Code != http.StatusOK {
		t.Fatalf("get journal status=%d", r.Code)
	}
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/journals/missing", ten, nil, nil); r.Code != http.StatusNotFound {
		t.Fatalf("missing journal status=%d, want 404", r.Code)
	}

	// Balance endpoint (OK + 404).
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/accounts/"+arID+"/balance", ten, nil, nil); r.Code != http.StatusOK {
		t.Fatalf("get balance status=%d", r.Code)
	}
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/accounts/missing/balance", ten, nil, nil); r.Code != http.StatusNotFound {
		t.Fatalf("missing balance status=%d, want 404", r.Code)
	}

	// Statement validation + JSON + date filters.
	for _, q := range []string{"?limit=0", "?limit=999", "?offset=-1", "?from=bad-date", "?to=bad-date"} {
		if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/accounts/"+arID+"/statement"+q, ten, nil, nil); r.Code != http.StatusBadRequest {
			t.Fatalf("statement %s status=%d, want 400", q, r.Code)
		}
	}
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/accounts/"+arID+"/statement?limit=10&offset=0&from=2020-01-01&to=2030-12-31", ten, nil, nil); r.Code != http.StatusOK {
		t.Fatalf("statement json status=%d: %s", r.Code, r.Body.String())
	}

	// Trial balance JSON + CSV.
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/reports/trial-balance?currency=USD", ten, nil, nil); r.Code != http.StatusOK {
		t.Fatalf("trial balance json status=%d: %s", r.Code, r.Body.String())
	}
	tbCSV := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/reports/trial-balance?currency=USD&format=csv", ten, nil, nil)
	if tbCSV.Code != http.StatusOK || !strings.Contains(tbCSV.Body.String(), "'=Formula AR") || !strings.Contains(tbCSV.Body.String(), "TOTAL") {
		t.Fatalf("trial balance csv status=%d body=%s", tbCSV.Code, tbCSV.Body.String())
	}

	// Aging report JSON + CSV + invalid kind.
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/reports/aging?kind=invalid", ten, nil, nil); r.Code != http.StatusBadRequest {
		t.Fatalf("aging invalid kind status=%d, want 400", r.Code)
	}
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/reports/aging?currency=USD", ten, nil, nil); r.Code != http.StatusOK {
		t.Fatalf("aging json status=%d: %s", r.Code, r.Body.String())
	}
	agCSV := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/reports/aging?kind=ar&currency=USD&format=csv", ten, nil, nil)
	if agCSV.Code != http.StatusOK || !strings.Contains(agCSV.Body.String(), "0_30_days") {
		t.Fatalf("aging csv status=%d body=%s", agCSV.Code, agCSV.Body.String())
	}

	// Invalid JSON body on create/post/reverse.
	if r := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/accounts", ten, "not-an-object", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("bad account json status=%d, want 400", r.Code)
	}
	if r := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals", ten, "not-an-object", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("bad journal json status=%d, want 400", r.Code)
	}
	if r := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals/x/reverse", ten, "not-an-object", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("bad reverse json status=%d, want 400", r.Code)
	}

	// CSV helper sanity checks.
	if sanitizeCSVCell("") != "" || sanitizeCSVCell("+1") != "'+1" || sanitizeCSVCell("ok") != "ok" {
		t.Fatal("sanitizeCSVCell unexpected output")
	}
}
