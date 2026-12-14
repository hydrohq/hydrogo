package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/auth"
)

func TestLedgerModuleInactiveContributesZeroRoutes(t *testing.T) {
	app, ts := newWorkflowTestServer(t, nil, []string{"auth", "collections"}, nil)
	admin, err := app.authSvc.CreateUser(context.Background(), "ledger-off-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	adminTok, _, _ := app.authSvc.CreateSession(context.Background(), admin.ID, "ua", "127.0.0.1", time.Hour)

	resp := doStaffRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/v1/admin/ledger/accounts", adminTok, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when ledger module disabled, got %d", resp.StatusCode)
	}

	if _, _, err := app.extensionRuntime().PostJournal(context.Background(), hydrogo.LedgerPostInput{
		Memo: "should fail",
		Lines: []hydrogo.LedgerLineInput{
			{AccountID: "a1", DebitMinor: 100},
			{AccountID: "a2", CreditMinor: 100},
		},
	}); !errors.Is(err, hydrogo.ErrLedgerDisabled) {
		t.Fatalf("expected ErrLedgerDisabled, got %v", err)
	}
}

func TestLedgerRoutesRBACHTTPAndRuntimeSDK(t *testing.T) {
	app, ts := newWorkflowTestServer(t, nil, []string{"auth", "collections", "ledger"}, nil)
	client := ts.Client()

	viewer, err := app.authSvc.CreateUser(context.Background(), "ledger-viewer@example.com", "Amber-River7!Cedar", auth.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := app.authSvc.CreateUser(context.Background(), "ledger-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	viewerTok, _, _ := app.authSvc.CreateSession(context.Background(), viewer.ID, "ua", "127.0.0.1", time.Hour)
	adminTok, _, _ := app.authSvc.CreateSession(context.Background(), admin.ID, "ua", "127.0.0.1", time.Hour)

	// Viewer can read, cannot write.
	listResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/ledger/accounts", viewerTok, "")
	listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("expected viewer GET accounts 200, got %d", listResp.StatusCode)
	}
	denyResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/ledger/accounts", viewerTok, `{"code":"100","name":"Cash","type":"asset","currency":"TRY"}`)
	denyResp.Body.Close()
	if denyResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected viewer POST account 403, got %d", denyResp.StatusCode)
	}

	// Admin creates cash and revenue accounts.
	createAcc := func(body string) string {
		r := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/ledger/accounts", adminTok, body)
		defer r.Body.Close()
		if r.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 create account, got %d", r.StatusCode)
		}
		var out struct {
			Data struct {
				Account struct {
					ID string `json:"id"`
				} `json:"account"`
			} `json:"data"`
		}
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Data.Account.ID
	}
	cashID := createAcc(`{"code":"100.01","name":"Main Cash","type":"asset","currency":"TRY"}`)
	revID := createAcc(`{"code":"600.01","name":"Clinic Income","type":"revenue","currency":"TRY"}`)

	// Post journal via HTTP with Idempotency-Key.
	postBody := `{"memo":"Appointment payment","reference_type":"invoice","reference_id":"inv_99","lines":[{"account_id":"` + cashID + `","debit_minor":120000},{"account_id":"` + revID + `","credit_minor":120000}]}`
	jResp := doStaffRequestWithHeaders(t, client, http.MethodPost, ts.URL+"/api/v1/admin/ledger/journals", adminTok, postBody, map[string]string{"Idempotency-Key": "adm-idem-1"})
	defer jResp.Body.Close()
	if jResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 post journal, got %d", jResp.StatusCode)
	}
	var jOut struct {
		Data struct {
			Journal struct {
				ID string `json:"id"`
			} `json:"journal"`
		} `json:"data"`
	}
	if err := json.NewDecoder(jResp.Body).Decode(&jOut); err != nil {
		t.Fatal(err)
	}

	// Viewer reads balance, statement, CSV, and daily reconcile.
	balResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/ledger/accounts/"+cashID+"/balance", viewerTok, "")
	defer balResp.Body.Close()
	if balResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 balance, got %d", balResp.StatusCode)
	}
	stmtResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/ledger/accounts/"+cashID+"/statement?format=csv", viewerTok, "")
	defer stmtResp.Body.Close()
	if stmtResp.StatusCode != http.StatusOK || !strings.Contains(stmtResp.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("expected 200 CSV statement, got %d %s", stmtResp.StatusCode, stmtResp.Header.Get("Content-Type"))
	}
	recResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/ledger/reconcile?account_id="+cashID, viewerTok, "")
	recResp.Body.Close()
	if recResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 reconcile, got %d", recResp.StatusCode)
	}

	// Extension Runtime SDK PostJournal, GetBalance, and ReverseJournal.
	rt := app.extensionRuntime()
	rtJournal, created, err := rt.PostJournal(context.Background(), hydrogo.LedgerPostInput{
		Memo: "Runtime extension charge",
		Lines: []hydrogo.LedgerLineInput{
			{AccountID: cashID, DebitMinor: 30000},
			{AccountID: revID, CreditMinor: 30000},
		},
	})
	if err != nil || !created {
		t.Fatalf("rt.PostJournal failed: err=%v created=%v", err, created)
	}
	rtBal, err := rt.Ledger().GetBalance(context.Background(), cashID)
	if err != nil || rtBal.BalanceMinor != 150000 {
		t.Fatalf("expected cash balance 150000, got %+v err=%v", rtBal, err)
	}
	if _, err := rt.ReverseJournal(context.Background(), rtJournal.ID, admin.ID, "sdk reversal"); err != nil {
		t.Fatalf("rt.ReverseJournal failed: %v", err)
	}
	rtBalAfter, err := rt.Ledger().GetBalance(context.Background(), cashID)
	if err != nil || rtBalAfter.BalanceMinor != 120000 {
		t.Fatalf("expected cash balance 120000 after reversal, got %+v err=%v", rtBalAfter, err)
	}
}
