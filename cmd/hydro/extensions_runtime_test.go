package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/members"
)

func newExtensionTestServer(t *testing.T, ext *hydrogo.App) (*serveApp, *httptest.Server) {
	t.Helper()
	root := t.TempDir()
	contentTypesDir := filepath.Join(root, "content-types")
	if err := os.MkdirAll(contentTypesDir, 0o750); err != nil {
		t.Fatal(err)
	}
	ordersYAML := `id: ext_orders
label: Extension Orders
public: true
access_rules:
  list: "public"
  read: "public"
  create: "public"
  update: "public"
  delete: "public"
fields:
  - {id: code, label: Code, kind: text, required: true}
  - {id: note, label: Note, kind: text}
`
	if err := os.WriteFile(filepath.Join(contentTypesDir, "ext_orders.yaml"), []byte(ordersYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		Profile: "compact",
		HTTP:    config.HTTP{Address: "127.0.0.1:0"},
		Database: config.Database{
			Dialect: database.SQLite,
			DSN:     filepath.Join(root, "ext.sqlite"),
		},
		Media:           config.Media{Dir: filepath.Join(root, "media")},
		ContentTypesDir: contentTypesDir,
		Modules:         []string{"auth", "members", "collections"},
		I18N:            config.I18N{Enabled: true, DefaultLocale: "en", Locales: []string{"en"}},
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app := &serveApp{
		ctx:     ctx,
		stop:    cancel,
		cfg:     cfg,
		devMode: true,
		modules: enabledModuleSet(cfg.Modules),
		logger:  newServeLogger(nil),
		extApp:  ext,
	}
	t.Cleanup(func() { _ = app.close() })

	if err := database.ApplyMigrations(ctx, mustOpenSQLite(t, cfg.Database.DSN), database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	for _, step := range []func() error{
		app.openDatabase,
		app.initAuth,
		app.initOptionalModules,
		app.initMedia,
		app.initAdminStudio,
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}

	routes, err := app.routes()
	if err != nil {
		t.Fatal(err)
	}
	sc, err := app.serverConfig(routes)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.NewHandler(sc))
	t.Cleanup(ts.Close)
	return app, ts
}

func mustOpenSQLite(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := database.Open(context.Background(), database.SQLite, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestExtensionHooksRoutesAndCronEndToEnd(t *testing.T) {
	ext := hydrogo.New()

	var afterMembers []string
	var recordEvents []string
	ext.OnBeforeMemberRegister(func(_ context.Context, e *hydrogo.MemberRegisterEvent) error {
		if e.Email == "raw@example.com" {
			return errors.New("raw internal failure")
		}
		if e.Email != "vip@example.com" {
			return hydrogo.Forbidden("invite required")
		}
		return nil
	})
	ext.OnAfterMemberRegister(func(_ context.Context, e *hydrogo.MemberRegisterEvent) {
		afterMembers = append(afterMembers, e.Email)
	})

	ext.OnBeforeRecordCreate("ext_orders", func(_ context.Context, e *hydrogo.RecordEvent) error {
		if e.Data["code"] == "INVALID" {
			return hydrogo.Unprocessable("invalid order code", map[string]string{"code": "blocked"})
		}
		e.Data["note"] = "from-hook"
		recordEvents = append(recordEvents, "before_create")
		return nil
	})
	ext.OnAfterRecordCreate("ext_orders", func(_ context.Context, e *hydrogo.RecordEvent) {
		recordEvents = append(recordEvents, "after_create:"+e.ID)
	})
	ext.OnBeforeRecordUpdate("ext_orders", func(_ context.Context, e *hydrogo.RecordEvent) error {
		recordEvents = append(recordEvents, "before_update:"+e.ID)
		return nil
	})
	ext.OnAfterRecordUpdate("ext_orders", func(_ context.Context, e *hydrogo.RecordEvent) {
		recordEvents = append(recordEvents, "after_update:"+e.ID)
	})
	ext.OnBeforeRecordDelete("ext_orders", func(_ context.Context, e *hydrogo.RecordEvent) error {
		recordEvents = append(recordEvents, "before_delete:"+e.ID)
		return nil
	})
	ext.OnAfterRecordDelete("ext_orders", func(_ context.Context, e *hydrogo.RecordEvent) {
		recordEvents = append(recordEvents, "after_delete:"+e.ID)
	})

	if err := ext.Route("POST /api/v1/custom/public", hydrogo.PublicAccess(), func(w http.ResponseWriter, r *http.Request) {
		rt, ok := hydrogo.RuntimeFromContext(r.Context())
		if !ok || rt.Records() == nil {
			hydrogo.WriteError(w, r, http.StatusInternalServerError, "missing runtime", nil)
			return
		}
		hydrogo.WriteData(w, http.StatusOK, map[string]string{"ok": "public"}, nil)
	}, hydrogo.CSRFExempt()); err != nil {
		t.Fatal(err)
	}
	if err := ext.Route("GET /api/v1/custom/member-me", hydrogo.RequireMember(), func(w http.ResponseWriter, r *http.Request) {
		m, ok := hydrogo.MemberFromContext(r.Context())
		if !ok {
			hydrogo.WriteError(w, r, http.StatusUnauthorized, "missing member", nil)
			return
		}
		hydrogo.WriteData(w, http.StatusOK, map[string]string{"email": m.Email}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	if err := ext.Route("GET /api/v1/admin/custom/staff", hydrogo.RequireStaff("content:write"), func(w http.ResponseWriter, r *http.Request) {
		s, ok := hydrogo.StaffFromContext(r.Context())
		if !ok {
			hydrogo.WriteError(w, r, http.StatusForbidden, "missing staff", nil)
			return
		}
		hydrogo.WriteData(w, http.StatusOK, map[string]string{"role": s.Role}, nil)
	}); err != nil {
		t.Fatal(err)
	}

	var cronHits atomic.Int32
	if err := ext.Cron("heartbeat", "* * * * *", func(context.Context, *hydrogo.Runtime) error {
		cronHits.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := ext.Cron("panicking-job", "* * * * *", func(context.Context, *hydrogo.Runtime) error {
		panic("cron boom")
	}); err != nil {
		t.Fatal(err)
	}

	app, ts := newExtensionTestServer(t, ext)
	client := ts.Client()

	// 1. Member registration hooks on mobile + web register.
	resp, err := client.Post(ts.URL+"/api/v1/mobile/member/auth/register", "application/json", strings.NewReader(`{"email":"nope@example.com","password":"Amber-River7!Cedar","device_id":"d1","platform":"ios"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for uninvited mobile signup, got %d", resp.StatusCode)
	}

	respRaw, err := doBrowserJSON(t, client, http.MethodPost, ts.URL+"/member/register", `{"email":"raw@example.com","password":"Amber-River7!Cedar"}`)
	if err != nil {
		t.Fatal(err)
	}
	respRaw.Body.Close()
	if respRaw.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on raw hook failure, got %d", respRaw.StatusCode)
	}

	respOK, err := client.Post(ts.URL+"/api/v1/mobile/member/auth/register", "application/json", strings.NewReader(`{"email":"vip@example.com","password":"Amber-River7!Cedar","device_id":"d1","platform":"ios"}`))
	if err != nil {
		t.Fatal(err)
	}
	var tokenPair auth.TokenPair
	if err := json.NewDecoder(respOK.Body).Decode(&tokenPair); err != nil {
		t.Fatal(err)
	}
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK || tokenPair.AccessToken == "" {
		t.Fatalf("expected 200 mobile token pair, got %d", respOK.StatusCode)
	}
	if len(afterMembers) != 1 || afterMembers[0] != "vip@example.com" {
		t.Fatalf("afterMembers = %v", afterMembers)
	}

	// 2. Custom routes: Public (CSRFExempt), RequireMember, RequireStaff.
	pubResp, err := client.Post(ts.URL+"/api/v1/custom/public", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	pubResp.Body.Close()
	if pubResp.StatusCode != http.StatusOK {
		t.Fatalf("custom public route status = %d", pubResp.StatusCode)
	}

	anonMemResp, err := client.Get(ts.URL + "/api/v1/custom/member-me")
	if err != nil {
		t.Fatal(err)
	}
	anonMemResp.Body.Close()
	if anonMemResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous member route status = %d, want 401", anonMemResp.StatusCode)
	}

	memReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/custom/member-me", nil)
	memReq.Header.Set("Authorization", "Bearer "+tokenPair.AccessToken)
	memResp, err := client.Do(memReq)
	if err != nil {
		t.Fatal(err)
	}
	memResp.Body.Close()
	if memResp.StatusCode != http.StatusOK {
		t.Fatalf("bearer member route status = %d", memResp.StatusCode)
	}

	// Also verify member cookie auth works on RequireMember.
	rawCookieTok, _, err := app.memberService.CreateSession(context.Background(), mustMemberID(t, app, "vip@example.com"), "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cookieReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/custom/member-me", nil)
	cookieReq.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: rawCookieTok})
	cookieResp, err := client.Do(cookieReq)
	if err != nil {
		t.Fatal(err)
	}
	cookieResp.Body.Close()
	if cookieResp.StatusCode != http.StatusOK {
		t.Fatalf("cookie member route status = %d", cookieResp.StatusCode)
	}

	// Staff route checks RBAC permission.
	adminUser, err := app.authSvc.CreateUser(context.Background(), "admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	viewerUser, err := app.authSvc.CreateUser(context.Background(), "viewer@example.com", "Amber-River7!Cedar", auth.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	viewerTok, _, err := app.authSvc.CreateSession(context.Background(), viewerUser.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminTok, _, err := app.authSvc.CreateSession(context.Background(), adminUser.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	anonStaffReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/admin/custom/staff", nil)
	anonStaffResp, err := client.Do(anonStaffReq)
	if err != nil {
		t.Fatal(err)
	}
	anonStaffResp.Body.Close()
	if anonStaffResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous staff route status = %d, want 401", anonStaffResp.StatusCode)
	}

	viewerReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/admin/custom/staff", nil)
	viewerReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: viewerTok})
	viewerResp, err := client.Do(viewerReq)
	if err != nil {
		t.Fatal(err)
	}
	viewerResp.Body.Close()
	if viewerResp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer staff route status = %d, want 403", viewerResp.StatusCode)
	}

	adminReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/admin/custom/staff", nil)
	adminReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: adminTok})
	adminResp, err := client.Do(adminReq)
	if err != nil {
		t.Fatal(err)
	}
	adminResp.Body.Close()
	if adminResp.StatusCode != http.StatusOK {
		t.Fatalf("admin staff route status = %d, want 200", adminResp.StatusCode)
	}

	// 3. Collection hooks via Public Content API: reject 422, mutate on create, update, delete.
	badRecResp, err := doBrowserJSON(t, client, http.MethodPost, ts.URL+"/api/v1/content/ext_orders", `{"code":"INVALID"}`)
	if err != nil {
		t.Fatal(err)
	}
	badRecResp.Body.Close()
	if badRecResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("rejected record status = %d, want 422", badRecResp.StatusCode)
	}

	createResp, err := doBrowserJSON(t, client, http.MethodPost, ts.URL+"/api/v1/content/ext_orders", `{"code":"ORD-900"}`)
	if err != nil {
		t.Fatal(err)
	}
	var createdEnvelope struct {
		Data struct {
			ID   string `json:"id"`
			Note string `json:"note"`
		} `json:"data"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&createdEnvelope); err != nil {
		t.Fatal(err)
	}
	createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated || createdEnvelope.Data.Note != "from-hook" {
		t.Fatalf("created status=%d data=%+v", createResp.StatusCode, createdEnvelope.Data)
	}

	updResp, err := doBrowserJSON(t, client, http.MethodPut, ts.URL+"/api/v1/content/ext_orders/"+createdEnvelope.Data.ID, `{"code":"ORD-900","note":"updated"}`)
	if err != nil {
		t.Fatal(err)
	}
	updResp.Body.Close()
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("update status = %d", updResp.StatusCode)
	}

	delResp, err := doBrowserJSON(t, client, http.MethodDelete, ts.URL+"/api/v1/content/ext_orders/"+createdEnvelope.Data.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", delResp.StatusCode)
	}
	if len(recordEvents) != 6 {
		t.Fatalf("expected 6 record hook events, got %v", recordEvents)
	}

	// 4. Cron scheduler executes once per minute (with panic recovery) and skips duplicate tick.
	minute := time.Date(2026, 12, 11, 15, 30, 0, 0, time.UTC)
	rt := app.extensionRuntime()
	fireExtensionCronsAt(context.Background(), ext, rt, app.db, app.cfg.Database.Dialect, minute, app.logger)
	fireExtensionCronsAt(context.Background(), ext, rt, app.db, app.cfg.Database.Dialect, minute, app.logger)
	if cronHits.Load() != 1 {
		t.Fatalf("cronHits = %d, want 1 (duplicate minute must be skipped)", cronHits.Load())
	}
}

func doBrowserJSON(t *testing.T, client *http.Client, method, url, body string) (*http.Response, error) {
	t.Helper()
	tok, err := security.GenerateCSRFToken()
	if err != nil {
		t.Fatal(err)
	}
	var req *http.Request
	if body != "" {
		req, err = http.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req, err = http.NewRequest(method, url, nil)
	}
	if err != nil {
		return nil, err
	}
	req.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: tok})
	req.Header.Set(security.CSRFHeaderName, tok)
	return client.Do(req)
}

func mustMemberID(t *testing.T, app *serveApp, email string) string {
	t.Helper()
	m, err := app.memberStore.GetByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}
