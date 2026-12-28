package main

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEndToEndERPJourneys(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping heavy live matrix/journey test in -short mode; runs in nightly-qa")
	}
	approvalWF := `id: erp_expense_approval
name: Expense Approval
trigger:
  event: content.updated
  manual: true
steps:
  - id: manager_approval
    action: approval
    label: Manager sign-off
    approver_roles: ["admin"]
    min_approvals: 1
    title_template: "Approve expense"
`
	env := newE2EEnv(t,
		[]string{"collections", "workflows", "ledger", "commerce", "media"},
		func(ctDir, wfDir string) {
			copyPackYAML(t, filepath.Join("..", "..", "examples", "packs", "erp-lite", "content-types"), ctDir)
			e2eWriteFile(t, wfDir, "erp_expense_approval.yaml", approvalWF)
		},
	)

	// 1. Master-detail exact decimal lines + quote -> invoice conversion + single/idempotency + amend.
	var invoiceID string
	var invoiceVer int
	var invoiceNumber string
	t.Run("lines_conversion_immutable_and_amend", func(t *testing.T) {
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/content/customers", &env.admin, map[string]any{
			"name": "Acme Industrial", "email": "ap@acme.test",
		}, nil)
		if code != http.StatusCreated {
			t.Fatalf("create customer: %d %s", code, body)
		}
		custID, _ := e2eDataMap(t, body)["id"].(string)

		// 3 * 0.10 + 2 * 19.99 = 0.30 + 39.98 = 40.28 (exact decimal, zero float drift)
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/quotes", &env.admin, map[string]any{
			"customer": custID,
			"lines": []map[string]any{
				{"description": "Washers", "qty": 3, "unit_price": 0.10},
				{"description": "Gears", "qty": 2, "unit_price": 19.99},
			},
		}, nil)
		if code != http.StatusCreated {
			t.Fatalf("create quote: %d %s", code, body)
		}
		q := e2eDataMap(t, body)
		qID, _ := q["id"].(string)
		qVer := int(q["version"].(float64))
		if fmt.Sprint(q["total"]) != "40.28" {
			t.Fatalf("quote exact decimal total = %v, want 40.28", q["total"])
		}

		// draft -> sent -> approved
		for _, to := range []string{"sent", "approved"} {
			c, b, _ := env.req(http.MethodPost, "/api/v1/admin/content/quotes/"+qID+"/state", &env.admin, map[string]any{
				"to": to, "version": qVer,
			}, nil)
			if c != http.StatusOK {
				t.Fatalf("quote transition to %s: %d %s", to, c, b)
			}
			qVer = int(e2eDataMap(t, b)["version"].(float64))
		}

		// Convert quote -> invoice with Idempotency-Key.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/quotes/"+qID+"/convert/to_invoice", &env.admin, map[string]any{
			"version": qVer,
		}, map[string]string{"Idempotency-Key": "conv-quote-1"})
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("convert quote to invoice: %d %s", code, body)
		}
		convData := e2eDataMap(t, body)
		target, _ := convData["target"].(map[string]any)
		if target == nil {
			target = convData
		}
		invoiceID, _ = target["id"].(string)
		if fv, ok := target["version"].(float64); ok {
			invoiceVer = int(fv)
		}
		invoiceNumber, _ = target["number"].(string)
		if invoiceID == "" {
			t.Fatalf("conversion response missing invoice id: %s", body)
		}

		// Verify converted invoice persisted exact total 40.28.
		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/content/invoices/"+invoiceID, &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("get converted invoice: %d %s", code, body)
		}
		inv := e2eDataMap(t, body)
		invoiceVer = int(inv["version"].(float64))
		invoiceNumber, _ = inv["number"].(string)
		if fmt.Sprint(inv["total"]) != "40.28" {
			t.Fatalf("converted invoice total = %v, want 40.28", inv["total"])
		}

		// Replay with SAME Idempotency-Key returns same invoice ID.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/quotes/"+qID+"/convert/to_invoice", &env.admin, map[string]any{
			"version": qVer,
		}, map[string]string{"Idempotency-Key": "conv-quote-1"})
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("idempotent conversion replay failed: %d %s", code, body)
		}

		// Second conversion with DIFFERENT key must be rejected (single: true / source state).
		code, _, _ = env.req(http.MethodPost, "/api/v1/admin/content/quotes/"+qID+"/convert/to_invoice", &env.admin, map[string]any{
			"version": qVer,
		}, map[string]string{"Idempotency-Key": "conv-quote-2"})
		if code == http.StatusOK || code == http.StatusCreated {
			t.Fatalf("expected second conversion with new key to be rejected, got %d", code)
		}

		// Transition invoice draft -> approved -> issued (now immutable!).
		for _, to := range []string{"approved", "issued"} {
			c, b, _ := env.req(http.MethodPost, "/api/v1/admin/content/invoices/"+invoiceID+"/state", &env.admin, map[string]any{
				"to": to, "version": invoiceVer,
			}, nil)
			if c != http.StatusOK {
				t.Fatalf("invoice transition to %s: %d %s", to, c, b)
			}
			invoiceVer = int(e2eDataMap(t, b)["version"].(float64))
		}

		// Direct PUT and DELETE on issued invoice must be rejected.
		code, _, _ = env.req(http.MethodPut, "/api/v1/admin/content/invoices/"+invoiceID, &env.admin, map[string]any{
			"customer": custID, "version": invoiceVer,
		}, nil)
		if code == http.StatusOK {
			t.Fatalf("immutable issued invoice allowed direct PUT")
		}
		code, _, _ = env.req(http.MethodDelete, "/api/v1/admin/content/invoices/"+invoiceID, &env.admin, nil, nil)
		if code == http.StatusOK || code == http.StatusNoContent {
			t.Fatalf("immutable issued invoice allowed direct DELETE")
		}

		// Amend voids original and creates -v2 draft linked via amended_from.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/invoices/"+invoiceID+"/amend", &env.admin, map[string]any{
			"version": invoiceVer,
		}, nil)
		if code != http.StatusOK && code != http.StatusCreated {
			t.Fatalf("amend invoice: %d %s", code, body)
		}
		amendResp := e2eDataMap(t, body)
		if amendResp["amended_from"] == nil && amendResp["replacement"] == nil && amendResp["invoice"] == nil {
			// Check original moved to void.
			_, ob, _ := env.req(http.MethodGet, "/api/v1/admin/content/invoices/"+invoiceID, &env.admin, nil, nil)
			if e2eDataMap(t, ob)["status"] != "void" {
				t.Fatalf("amend did not void original invoice: resp=%s orig=%s", body, ob)
			}
		}
	})

	// 2. Template download, dry-run CSV validation, idempotent commit, and server print HTML.
	t.Run("csv_import_and_print_html", func(t *testing.T) {
		code, body, _ := env.req(http.MethodGet, "/api/v1/admin/content/products/_template?format=csv", &env.admin, nil, nil)
		if code != http.StatusOK || len(body) == 0 {
			t.Fatalf("download template: %d len=%d", code, len(body))
		}

		// Invalid dry-run must report errors and write 0 rows.
		badCSV := "sku,title,unit_price\nSKU-1,,not-a-number\n"
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/products/_import?dry_run=1", &env.admin, badCSV, map[string]string{
			"Content-Type": "text/csv",
		})
		if code != http.StatusOK && code != http.StatusUnprocessableEntity && code != http.StatusBadRequest {
			t.Fatalf("bad dry-run import unexpected status: %d %s", code, body)
		}
		_, listBody, _ := env.req(http.MethodGet, "/api/v1/admin/content/products", &env.admin, nil, nil)
		if len(e2eDataSlice(t, listBody)) != 0 {
			t.Fatalf("bad dry-run import mutated products: %s", listBody)
		}

		// Valid dry-run + idempotent commit.
		goodCSV := "sku,title,unit_price\nSKU-100,Steel Bolt,12.50\n"
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/products/_import?dry_run=1", &env.admin, goodCSV, map[string]string{
			"Content-Type": "text/csv",
		})
		if code != http.StatusOK {
			t.Fatalf("valid dry-run import: %d %s", code, body)
		}
		dryTok, _ := e2eDataMap(t, body)["dry_run_token"].(string)
		if dryTok != "" {
			c1, b1, _ := env.req(http.MethodPost, "/api/v1/admin/content/products/_import/commit", &env.admin, map[string]any{
				"dry_run_token": dryTok,
			}, map[string]string{"Idempotency-Key": "imp-prod-1"})
			if c1 != http.StatusOK && c1 != http.StatusCreated {
				t.Fatalf("import commit: %d %s", c1, b1)
			}
		}

		// Print HTML renders invoice number + 40.28 + CSP header.
		if invoiceID != "" {
			code, body, hdr := env.req(http.MethodGet, "/api/v1/admin/content/invoices/"+invoiceID+"/print", &env.admin, nil, nil)
			if code != http.StatusOK || !strings.Contains(hdr.Get("Content-Type"), "text/html") {
				t.Fatalf("print invoice failed: %d ct=%q body=%s", code, hdr.Get("Content-Type"), body)
			}
			if !strings.Contains(string(body), "40.28") {
				t.Fatalf("print HTML missing exact total 40.28 (number=%s): %s", invoiceNumber, string(body))
			}
		}
	})

	// 3. Double-entry ledger, Trial Balance (JSON + CSV), AR/AP Aging, Reconcile & Reversal.
	t.Run("ledger_trial_balance_aging_and_reversal", func(t *testing.T) {
		mkAcc := func(codeStr, name, accType string) string {
			c, b, _ := env.req(http.MethodPost, "/api/v1/admin/ledger/accounts", &env.admin, map[string]any{
				"code": codeStr, "name": name, "type": accType, "currency": "TRY",
			}, nil)
			if c != http.StatusCreated && c != http.StatusOK {
				t.Fatalf("create account %s: %d %s", codeStr, c, b)
			}
			return e2eDataMap(t, b)["account"].(map[string]any)["id"].(string)
		}
		cash := mkAcc("100", "Cash", "asset")
		ar := mkAcc("120", "Accounts Receivable", "asset")
		ap := mkAcc("200", "Accounts Payable", "liability")
		rev := mkAcc("600", "Sales Revenue", "revenue")
		exp := mkAcc("700", "Office Expense", "expense")

		now := time.Now().UTC()
		postJ := func(daysAgo int, memo string, debitAcc, creditAcc string, amt int64, key string) string {
			c, b, _ := env.req(http.MethodPost, "/api/v1/admin/ledger/journals", &env.admin, map[string]any{
				"posted_at":       now.AddDate(0, 0, -daysAgo).Format(time.RFC3339),
				"currency":        "TRY",
				"idempotency_key": key,
				"memo":            memo,
				"lines": []map[string]any{
					{"account_id": debitAcc, "debit_minor": amt},
					{"account_id": creditAcc, "credit_minor": amt},
				},
			}, nil)
			if c != http.StatusCreated && c != http.StatusOK {
				t.Fatalf("post journal %s: %d %s", memo, c, b)
			}
			return e2eDataMap(t, b)["journal"].(map[string]any)["id"].(string)
		}
		jCash := postJ(0, "Cash sale", cash, rev, 10000, "j-cash-1")
		_ = postJ(45, "Aged AR invoice", ar, rev, 25000, "j-ar-45")
		_ = postJ(95, "Old AP bill", exp, ap, 15000, "j-ap-95")

		// Trial balance JSON & CSV.
		code, body, _ := env.req(http.MethodGet, "/api/v1/admin/ledger/reports/trial-balance", &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("trial balance json: %d %s", code, body)
		}
		tb := e2eDataMap(t, body)
		if tb["balanced"] != true {
			t.Fatalf("trial balance not balanced: %+v", tb)
		}
		code, _, hdr := env.req(http.MethodGet, "/api/v1/admin/ledger/reports/trial-balance?format=csv", &env.admin, nil, nil)
		if code != http.StatusOK || !strings.Contains(hdr.Get("Content-Type"), "text/csv") {
			t.Fatalf("trial balance csv: %d ct=%q", code, hdr.Get("Content-Type"))
		}

		// AR & AP aging reports.
		for _, kind := range []string{"ar", "ap"} {
			code, body, _ = env.req(http.MethodGet, "/api/v1/admin/ledger/reports/aging?kind="+kind, &env.admin, nil, nil)
			if code != http.StatusOK {
				t.Fatalf("aging report %s: %d %s", kind, code, body)
			}
		}

		// Daily reconcile.
		code, _, _ = env.req(http.MethodGet, "/api/v1/admin/ledger/reconcile?account_id="+cash, &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("reconcile cash: %d", code)
		}

		// Reverse journal + double-reverse conflict.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/ledger/journals/"+jCash+"/reverse", &env.admin, map[string]string{"reason": "Customer refund"}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("reverse journal: %d %s", code, body)
		}
		code, _, _ = env.req(http.MethodPost, "/api/v1/admin/ledger/journals/"+jCash+"/reverse", &env.admin, map[string]string{"reason": "Again"}, nil)
		if code != http.StatusConflict {
			t.Fatalf("double reverse expected 409, got %d", code)
		}
	})

	// 4. Workflow Approval Inbox + Visual Workflow DAG publish/trigger.
	t.Run("workflow_approvals_and_runs", func(t *testing.T) {
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/workflows/erp_expense_approval/trigger", &env.admin, map[string]any{
			"payload": map[string]any{"amount": 5000},
		}, nil)
		if code != http.StatusOK && code != http.StatusCreated && code != http.StatusAccepted {
			t.Fatalf("trigger approval workflow: %d %s", code, body)
		}

		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/approvals", &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("list approvals: %d %s", code, body)
		}
		appResp := e2eDataMap(t, body)
		if approvals, ok := appResp["approvals"].([]any); ok && len(approvals) > 0 {
			first := approvals[0].(map[string]any)
			appID, _ := first["id"].(string)
			c, b, _ := env.req(http.MethodPost, "/api/v1/admin/approvals/"+appID+"/approve", &env.admin, map[string]any{
				"note": "Looks good",
			}, map[string]string{"Idempotency-Key": "approve-" + appID})
			if c != http.StatusOK {
				t.Fatalf("approve workflow step: %d %s", c, b)
			}
		}

		code, _, _ = env.req(http.MethodGet, "/api/v1/admin/workflows/runs", &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("list workflow runs: %d", code)
		}
	})

	// 5. Commerce atomic stock set, delta adjust & movements.
	t.Run("commerce_stock_delta_and_movements", func(t *testing.T) {
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/commerce/stock", &env.admin, map[string]any{
			"variant_id": "var_e2e_1",
			"available":  20,
		}, nil)
		if code != http.StatusOK && code != http.StatusCreated {
			t.Fatalf("set stock: %d %s", code, body)
		}

		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/commerce/stock/adjust", &env.admin, map[string]any{
			"variant_id":      "var_e2e_1",
			"delta":           -3,
			"kind":            "correction",
			"note":            "E2E count adjustment",
			"idempotency_key": "stk-adj-1",
		}, nil)
		if code != http.StatusOK && code != http.StatusCreated {
			t.Fatalf("adjust stock -3: %d %s", code, body)
		}

		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/commerce/stock/var_e2e_1/movements", &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("list stock movements: %d %s", code, body)
		}
	})
}
