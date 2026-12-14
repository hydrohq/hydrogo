package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/ledger"
	"github.com/hydrohq/hydrogo/modules/ledger/repository/sqlstore"
)

func setupLedgerHTTPMux(t *testing.T) (*http.ServeMux, ledger.Service, *[]string) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "ledger-http.sqlite"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	svc := ledger.Service{Repository: sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}}
	audits := &[]string{}
	h := Handler{
		Service:      svc,
		AdminActorID: func(*http.Request) string { return "usr_admin" },
		RecordAudit:  func(_ *http.Request, action, target string) { *audits = append(*audits, action+":"+target) },
	}
	mux := http.NewServeMux()
	for _, rt := range h.Routes() {
		mux.Handle(rt.Pattern, rt.Handler)
	}
	return mux, svc, audits
}

func doLedgerReq(t *testing.T, mux *http.ServeMux, method, target, tenantID string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req = req.WithContext(tenant.WithScope(req.Context(), tenant.Scope{TenantID: tenantID, Slug: tenantID}))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestLedgerHTTPWorkflowAndCSVSanitization(t *testing.T) {
	mux, _, audits := setupLedgerHTTPMux(t)
	ten := "ten_clinic"

	// Create asset & revenue accounts.
	res1 := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/accounts", ten, ledger.CreateAccountInput{
		Code: "100.01", Name: "Kasa", Type: ledger.AccountAsset, Currency: "TRY",
	}, nil)
	if res1.Code != http.StatusCreated {
		t.Fatalf("expected 201 create cash, got %d: %s", res1.Code, res1.Body.String())
	}
	var acc1Resp struct {
		Data struct {
			Account ledger.Account `json:"account"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res1.Body.Bytes(), &acc1Resp); err != nil {
		t.Fatal(err)
	}
	cashID := acc1Resp.Data.Account.ID

	res2 := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/accounts", ten, ledger.CreateAccountInput{
		Code: "600.01", Name: "Gelir", Type: ledger.AccountRevenue, Currency: "TRY",
	}, nil)
	if res2.Code != http.StatusCreated {
		t.Fatalf("expected 201 create rev, got %d", res2.Code)
	}
	var acc2Resp struct {
		Data struct {
			Account ledger.Account `json:"account"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res2.Body.Bytes(), &acc2Resp); err != nil {
		t.Fatal(err)
	}
	revID := acc2Resp.Data.Account.ID

	// Duplicate code returns 409.
	dupRes := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/accounts", ten, ledger.CreateAccountInput{
		Code: "100.01", Name: "Dup", Type: ledger.AccountAsset, Currency: "TRY",
	}, nil)
	if dupRes.Code != http.StatusConflict {
		t.Fatalf("expected 409 duplicate code, got %d", dupRes.Code)
	}

	// Post journal with formula-like memo to verify CSV sanitization later.
	jRes := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals", ten, ledger.PostJournalInput{
		Memo:          "=cmd|'/C calc'!A0",
		ReferenceType: "appointment",
		ReferenceID:   "apt_42",
		Lines: []ledger.JournalLineInput{
			{AccountID: cashID, DebitMinor: 75000},
			{AccountID: revID, CreditMinor: 75000},
		},
	}, map[string]string{"Idempotency-Key": "http-idem-1"})
	if jRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 post journal, got %d: %s", jRes.Code, jRes.Body.String())
	}
	var jResp struct {
		Data struct {
			Journal ledger.Journal `json:"journal"`
		} `json:"data"`
	}
	if err := json.Unmarshal(jRes.Body.Bytes(), &jResp); err != nil {
		t.Fatal(err)
	}
	journalID := jResp.Data.Journal.ID

	// Idempotent HTTP replay returns 200 OK.
	replayRes := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals", ten, ledger.PostJournalInput{
		Memo:          "=cmd|'/C calc'!A0",
		ReferenceType: "appointment",
		ReferenceID:   "apt_42",
		Lines: []ledger.JournalLineInput{
			{AccountID: cashID, DebitMinor: 75000},
			{AccountID: revID, CreditMinor: 75000},
		},
	}, map[string]string{"Idempotency-Key": "http-idem-1"})
	if replayRes.Code != http.StatusOK {
		t.Fatalf("expected 200 idempotent replay, got %d", replayRes.Code)
	}

	// Empty reversal reason returns 422 validation error.
	badRev := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals/"+journalID+"/reverse", ten, map[string]string{"reason": " "}, nil)
	if badRev.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for missing reversal reason, got %d: %s", badRev.Code, badRev.Body.String())
	}

	// CSV export sanitizes leading '=' formula.
	csvRes := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/accounts/"+cashID+"/statement?format=csv", ten, nil, nil)
	if csvRes.Code != http.StatusOK {
		t.Fatalf("expected 200 csv, got %d", csvRes.Code)
	}
	if !strings.Contains(csvRes.Body.String(), "'=cmd|'/C calc'!A0") {
		t.Fatalf("expected formula-escaped memo in CSV output, got %s", csvRes.Body.String())
	}

	// Reconcile missing account_id returns 400, valid returns 200.
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/reconcile", ten, nil, nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 missing account_id, got %d", r.Code)
	}
	if r := doLedgerReq(t, mux, http.MethodGet, "/api/v1/admin/ledger/reconcile?account_id="+cashID, ten, nil, nil); r.Code != http.StatusOK {
		t.Fatalf("expected 200 reconcile, got %d", r.Code)
	}

	// Reverse journal succeeds with 201 and second reverse returns 409.
	revRes := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals/"+journalID+"/reverse", ten, map[string]string{"reason": "Cancelled"}, nil)
	if revRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 reverse, got %d: %s", revRes.Code, revRes.Body.String())
	}
	revDup := doLedgerReq(t, mux, http.MethodPost, "/api/v1/admin/ledger/journals/"+journalID+"/reverse", ten, map[string]string{"reason": "Again"}, nil)
	if revDup.Code != http.StatusConflict {
		t.Fatalf("expected 409 second reverse, got %d", revDup.Code)
	}

	if len(*audits) != 4 {
		t.Fatalf("expected 4 audit records (2 accounts + 1 post + 1 reverse), got %v", *audits)
	}
}
