package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/printdoc"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const printCompanyYAML = `id: print_companies
label: Companies
title_field: name
fields:
  - {id: name, label: Name, kind: text, required: true}
  - {id: slug, label: Slug, kind: text, required: true, unique: true}
`

const printRelationWidgetYAML = `id: print_jobs
label: Print Jobs
title_field: title
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: client, label: Client, kind: text, widget: relation, to: print_companies, value_field: slug}
`

const printInvoiceYAML = `id: invoices
label: Invoices
title_field: number
fields:
  - {id: number, label: Number, kind: text, required: true}
  - {id: customer, label: Customer, kind: text, required: true}
  - {id: internal_note, label: Internal Note, kind: text, permission: invoices.internal}
  - {id: owner_email, label: Owner, kind: text}
access:
  owner: owner_email
  all: invoices.read_all
`

func TestAdminPrintTemplatesList(t *testing.T) {
	service, types := newServiceFor(t, printInvoiceYAML)

	denied := adminMux(AdminAPI{Service: service, Types: types, Authorize: func(*http.Request, bool) bool { return false }})
	if res, _ := call(t, denied, http.MethodGet, "/api/v1/admin/print/templates", ""); res.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when unauthorized, got %d", res.Code)
	}

	allowed := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	res, body := call(t, allowed, http.MethodGet, "/api/v1/admin/print/templates", "")
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.Code, res.Body)
	}
	payload := data(t, body)
	if payload["pdf_enabled"] != false {
		t.Fatalf("expected pdf_enabled=false by default, got %v", payload["pdf_enabled"])
	}
	templates, ok := payload["templates"].([]any)
	if !ok || len(templates) < 5 {
		t.Fatalf("expected >= 5 templates, got %v", payload["templates"])
	}
}

func TestAdminPrintHTMLXSSAndCSP(t *testing.T) {
	service, types := newServiceFor(t, adminFAQ)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})

	created, body := call(t, admin, http.MethodPost, AdminAPIPath+"/faq", `{"question":"<script>alert(1)</script> \"><img src=x onerror=alert(1)>","category":"billing"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, body)["id"].(string)

	req := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/faq/"+id+"/print/invoice?profile=80mm", nil)
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("print: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options: nosniff")
	}
	if rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("missing X-Frame-Options: SAMEORIGIN")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing Cache-Control: no-store")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'none'") || !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("unexpected CSP header: %q", csp)
	}
	if !strings.Contains(csp, "'sha256-") {
		t.Fatalf("expected sha256 style hash in CSP: %q", csp)
	}

	html := rec.Body.String()
	if strings.Contains(html, "<script") || strings.Contains(html, "<img") {
		t.Fatalf("XSS payload was not escaped in HTML output:\n%s", html)
	}
	if !strings.Contains(html, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("expected escaped script text in output")
	}
	if !strings.Contains(html, `data-profile="80mm"`) {
		t.Fatalf("expected 80mm profile in rendered HTML")
	}

	// Invalid profile returns 400.
	badProfile := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/faq/"+id+"/print/invoice?profile=letter", nil)
	badRec := httptest.NewRecorder()
	admin.ServeHTTP(badRec, badProfile)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid profile, got %d", badRec.Code)
	}
}

func TestAdminPrintPathTraversalRejected(t *testing.T) {
	service, types := newServiceFor(t, adminFAQ)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})

	created, body := call(t, admin, http.MethodPost, AdminAPIPath+"/faq", `{"question":"Safe?"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, body)["id"].(string)

	for _, target := range []string{
		AdminAPIPath + "/faq/" + id + "/print/..%2fsecret",
		AdminAPIPath + "/faq/" + id + "/print?template=../etc/passwd",
		AdminAPIPath + "/faq/" + id + "/print?template=bad.html",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		admin.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", target, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/faq/"+id+"/print/unknown_tpl", nil)
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown template: got %d, want 404", rec.Code)
	}
}

func TestAdminPrintPermissionsOwnerAndFieldRedaction(t *testing.T) {
	service, types := newServiceFor(t, printInvoiceYAML)
	currentUser := "alice@example.com"
	allowInternal := false
	admin := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Subject:   func(*http.Request) string { return currentUser },
		Can: func(_ *http.Request, perm string) bool {
			if perm == "invoices.internal" {
				return allowInternal
			}
			if perm == "invoices.read_all" {
				return false
			}
			return true
		},
	})

	created, body := call(t, admin, http.MethodPost, AdminAPIPath+"/invoices", `{"number":"INV-100","customer":"Acme","internal_note":"SECRET_MARGIN_42"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, body)["id"].(string)

	// Owner can print, but internal_note is redacted when Can("invoices.internal") is false.
	req := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/invoices/"+id+"/print/invoice", nil)
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner print: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "SECRET_MARGIN_42") {
		t.Fatalf("permissioned field leaked into print HTML")
	}

	// Non-owner cannot print.
	currentUser = "bob@example.com"
	req2 := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/invoices/"+id+"/print/invoice", nil)
	rec2 := httptest.NewRecorder()
	admin.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("non-owner print: got %d, want 404", rec2.Code)
	}
}

func TestAdminPrintTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db := migratedSQLite(t)

	def := Definition{
		ID:     "faq",
		Label:  "FAQ",
		Public: true,
		Fields: []Field{{ID: "question", Label: "Question", Kind: "text", Required: true}},
	}
	schemas, err := Schemas([]Definition{def})
	if err != nil {
		t.Fatal(err)
	}

	scopeA, err := tenant.NewScope("tenant_a", "alpha")
	if err != nil {
		t.Fatalf("NewScope A: %v", err)
	}
	scopeB, err := tenant.NewScope("tenant_b", "beta")
	if err != nil {
		t.Fatalf("NewScope B: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, tid := range []string{"tenant_a", "tenant_b"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO tenants (tenant_id, state, default_locale, timezone, created_at, updated_at) VALUES (?, 'active', 'en', 'UTC', ?, ?)`,
			tid, now, now,
		); err != nil {
			t.Fatal(err)
		}
	}

	store := sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	service := collections.Service{Repository: store}
	for _, sc := range []tenant.Scope{scopeA, scopeB} {
		if err := service.SyncSchemas(tenant.WithScope(ctx, sc), schemas); err != nil {
			t.Fatal(err)
		}
	}

	// Create record in tenant A.
	ctxA := tenant.WithScope(ctx, scopeA)
	recA, err := service.CreateRecord(ctxA, "faq", map[string]any{"question": "Tenant A Secret"})
	if err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}

	admin := adminMux(AdminAPI{Service: service, Types: []Definition{def}, Authorize: allowAll})

	// Tenant A can print it.
	reqA := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/faq/"+recA.ID+"/print/document", nil).WithContext(ctxA)
	resA := httptest.NewRecorder()
	admin.ServeHTTP(resA, reqA)
	if resA.Code != http.StatusOK || !strings.Contains(resA.Body.String(), "Tenant A Secret") {
		t.Fatalf("tenant A print failed: %d %s", resA.Code, resA.Body.String())
	}

	// Tenant B cannot see or print Tenant A's record.
	ctxB := tenant.WithScope(ctx, scopeB)
	reqB := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/faq/"+recA.ID+"/print/document", nil).WithContext(ctxB)
	resB := httptest.NewRecorder()
	admin.ServeHTTP(resB, reqB)
	if resB.Code != http.StatusNotFound {
		t.Fatalf("tenant B print: got %d, want 404", resB.Code)
	}
}

func TestAdminPrintPDFSidecar(t *testing.T) {
	service, types := newServiceFor(t, adminFAQ)

	// Default disabled -> 501 Not Implemented.
	disabledAdmin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	created, body := call(t, disabledAdmin, http.MethodPost, AdminAPIPath+"/faq", `{"question":"PDF Test"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, body)["id"].(string)

	req := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/faq/"+id+"/print/invoice?format=pdf", nil)
	rec := httptest.NewRecorder()
	disabledAdmin.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501 when PDF sidecar disabled, got %d %s", rec.Code, rec.Body.String())
	}

	// Enabled mock sidecar -> 200 application/pdf.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload printdoc.PDFRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if payload.Profile != printdoc.ProfileA5 || !strings.Contains(payload.HTML, "PDF Test") {
			http.Error(w, "unexpected payload", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.4\n%%EOF"))
	}))
	defer srv.Close()

	sidecar, err := printdoc.NewSidecarClient(printdoc.SidecarConfig{Enabled: true, Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("NewSidecarClient: %v", err)
	}
	enabledAdmin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, PDFConverter: sidecar})
	reqPDF := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/faq/"+id+"/print/invoice?profile=A5&format=pdf", nil)
	recPDF := httptest.NewRecorder()
	enabledAdmin.ServeHTTP(recPDF, reqPDF)
	if recPDF.Code != http.StatusOK {
		t.Fatalf("expected 200 PDF, got %d %s", recPDF.Code, recPDF.Body.String())
	}
	if ct := recPDF.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("expected application/pdf, got %q", ct)
	}
	if !strings.HasPrefix(recPDF.Body.String(), "%PDF-") {
		t.Fatalf("expected PDF bytes")
	}
}

func TestAdminPrintResolvesRelationWidgetValueField(t *testing.T) {
	service, types := newServiceFor(t, printCompanyYAML, printRelationWidgetYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})

	company, body := call(t, admin, http.MethodPost, AdminAPIPath+"/print_companies", `{"name":"Acme Corp","slug":"acme-co"}`)
	if company.Code != http.StatusCreated {
		t.Fatalf("create company: %d %s", company.Code, company.Body)
	}
	_ = data(t, body)
	job, body := call(t, admin, http.MethodPost, AdminAPIPath+"/print_jobs", `{"title":"Installation","client":"acme-co"}`)
	if job.Code != http.StatusCreated {
		t.Fatalf("create job: %d %s", job.Code, job.Body)
	}
	id := data(t, body)["id"].(string)
	req := httptest.NewRequest(http.MethodGet, AdminAPIPath+"/print_jobs/"+id+"/print", nil)
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("print job: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Acme Corp") {
		t.Fatalf("print output did not resolve relation widget client to company name: %s", rec.Body.String())
	}
}
