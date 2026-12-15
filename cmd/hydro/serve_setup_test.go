package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	authstore "github.com/hydrohq/hydrogo/internal/auth/sqlstore"
	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/scaffold"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/testdb"
)

func TestParseServeArgsZeroConfigMode(t *testing.T) {
	for _, key := range []string{"HYDRO_ENV", "APP_ENV", "GO_ENV", "HYDRO_DATABASE_DSN", "HYDRO_DATABASE_DIALECT"} {
		if prev, ok := os.LookupEnv(key); ok {
			t.Cleanup(func() { _ = os.Setenv(key, prev) })
		} else {
			t.Cleanup(func() { _ = os.Unsetenv(key) })
		}
		_ = os.Unsetenv(key)
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	var stderr bytes.Buffer
	opts, cfg, err := parseServeArgs(nil, &stderr)
	if err != nil {
		t.Fatalf("expected zero-config parseServeArgs to succeed, got: %v", err)
	}
	if !opts.zeroConfig {
		t.Fatalf("expected opts.zeroConfig = true")
	}
	if cfg.Database.Dialect != database.SQLite || cfg.Database.DSN != filepath.Join(".", "hydro_data", "hydro.db") {
		t.Fatalf("unexpected zero-config DB: %+v", cfg.Database)
	}
	if cfg.Media.Dir != filepath.Join(".", "hydro_data", "media") || cfg.ContentTypesDir != "content-types" {
		t.Fatalf("unexpected zero-config dirs: media=%q content_types=%q", cfg.Media.Dir, cfg.ContentTypesDir)
	}
	if cfg.I18N.DefaultLocale != "en" {
		t.Fatalf("zero-config default locale = %q, want en", cfg.I18N.DefaultLocale)
	}
	for _, sub := range []string{"hydro_data", filepath.Join("hydro_data", "media"), "content-types"} {
		if info, statErr := os.Stat(filepath.Join(dir, sub)); statErr != nil || !info.IsDir() {
			t.Fatalf("expected directory %q to exist: %v", sub, statErr)
		}
	}

	t.Run("disabled when HYDRO_DATABASE_DSN is set", func(t *testing.T) {
		t.Setenv("HYDRO_DATABASE_DSN", filepath.Join(dir, "explicit.db"))
		gotOpts, _, err := parseServeArgs(nil, &stderr)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotOpts.zeroConfig {
			t.Fatalf("expected opts.zeroConfig = false when HYDRO_DATABASE_DSN is set")
		}
	})

	t.Run("disabled in production", func(t *testing.T) {
		t.Setenv("HYDRO_ENV", "production")
		_, _, err := parseServeArgs(nil, &stderr)
		if err == nil || !strings.Contains(err.Error(), "database DSN is required") {
			t.Fatalf("expected DSN error in production without config, got: %v", err)
		}
	})

	t.Run("disabled when config.yaml exists", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("profile: compact\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := parseServeArgs(nil, &stderr)
		if err == nil || !strings.Contains(err.Error(), "database DSN is required") {
			t.Fatalf("expected DSN error when config.yaml exists without DSN, got: %v", err)
		}
	})

	t.Run("auto-loads valid config.yaml in cwd without --config flag", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("profile: compact\ndatabase:\n  dialect: sqlite\n  dsn: data/app.db\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gotOpts, gotCfg, err := parseServeArgs(nil, &stderr)
		if err != nil {
			t.Fatalf("expected auto-loaded config.yaml to succeed, got: %v", err)
		}
		if gotOpts.zeroConfig {
			t.Fatalf("expected opts.zeroConfig = false when config.yaml exists")
		}
		if gotCfg.Database.DSN != "data/app.db" {
			t.Fatalf("database.dsn = %q, want data/app.db", gotCfg.Database.DSN)
		}
	})

	t.Run("doctor/validate auto-detects hydro_data/hydro.db in zero-config dir", func(t *testing.T) {
		zeroDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(zeroDir, "hydro_data", "media"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(zeroDir, "hydro_data", "hydro.db"), []byte("sqlite"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(zeroDir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(wd) })

		flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
		values := addRuntimeFlags(flags)
		_ = flags.Parse(nil)

		gotCfg, err := loadRuntimeConfig(flags, values)
		if err != nil {
			t.Fatalf("expected loadRuntimeConfig to detect hydro_data/hydro.db, got: %v", err)
		}
		if gotCfg.Database.DSN != filepath.Join(".", "hydro_data", "hydro.db") {
			t.Fatalf("database.dsn = %q, want ./hydro_data/hydro.db", gotCfg.Database.DSN)
		}
		if gotCfg.Media.Dir != filepath.Join(".", "hydro_data", "media") {
			t.Fatalf("media.dir = %q, want ./hydro_data/media", gotCfg.Media.Dir)
		}

		t.Setenv("HYDRO_ENV", "production")
		if _, err := loadRuntimeConfig(flags, values); err == nil {
			t.Fatal("expected production loadRuntimeConfig without DSN to fail closed")
		}
	})
}

func newTestSetupApp(t *testing.T, withExistingAdmin bool) (*serveApp, http.Handler, string) {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(root, "setup.db")
	db, err := database.Open(context.Background(), database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	modules := enabledModuleSet([]string{"core", "auth", "pages", "media", "site", "collections"})
	testdb.CopyWithModules(t, dbPath, modules)

	userStore := authstore.NewUserStore(db, database.SQLite)
	sessionStore := authstore.NewSessionStore(db, database.SQLite)
	authSvc := auth.NewAuthService(userStore, sessionStore, nil, auth.DefaultArgon2Params)
	if withExistingAdmin {
		if _, err := authSvc.CreateUser(context.Background(), "existing@example.com", "StrongPass-2026!", auth.RoleAdmin); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	app := &serveApp{
		ctx:            context.Background(),
		stop:           func() {},
		stderr:         &stderr,
		cfg:            config.Config{Profile: capacity.Compact, HTTP: config.HTTP{Address: "127.0.0.1:8080"}, Database: config.Database{Dialect: database.SQLite, DSN: dbPath}, Media: config.Media{Dir: filepath.Join(root, "media")}, ContentTypesDir: filepath.Join(root, "content-types"), Modules: []string{"core", "auth", "pages", "media", "site", "collections"}},
		modules:        modules,
		db:             db,
		userStore:      userStore,
		sessionStore:   sessionStore,
		authSvc:        authSvc,
		auditRecorder:  newAuditRecorder(db, database.SQLite, false),
		contentLocales: contenttypes.Locales{Default: "en", All: []string{"en"}},
	}
	if err := app.initFirstRunSetup(); err != nil {
		t.Fatal(err)
	}
	handler := server.NewHandler(server.Config{
		Address: "127.0.0.1:8080",
		AuthSvc: authSvc,
		Routes:  app.setupRoutes(),
	})

	var rawToken string
	if app.setupURL != "" {
		_, rawToken, _ = strings.Cut(app.setupURL, "token=")
	}
	return app, handler, rawToken
}

func csrfRequest(method, url string, body []byte) *http.Request {
	req := httptest.NewRequest(method, url, bytes.NewReader(body))
	if method != http.MethodGet {
		csrf := strings.Repeat("a", 64)
		req.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: csrf})
		req.Header.Set(security.CSRFHeaderName, csrf)
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func TestFirstRunSetupLifecycle(t *testing.T) {
	app, handler, token := newTestSetupApp(t, false)
	if token == "" {
		t.Fatal("expected first-run setup token to be generated")
	}
	stderr := app.stderr.(*bytes.Buffer).String()
	if !strings.Contains(stderr, "/admin/setup?token=") || !strings.Contains(stderr, "/api/v1/openapi.json") {
		t.Fatalf("expected setup and openapi URLs in stderr, got:\n%s", stderr)
	}

	// Invalid token status check returns token_valid=false
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status?token=wrong", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status with wrong token = %d, want 200", rec.Code)
	}
	var statusResp struct {
		Data struct {
			Required   bool `json:"required"`
			TokenValid bool `json:"token_valid"`
			Expired    bool `json:"expired"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatal(err)
	}
	if !statusResp.Data.Required || statusResp.Data.TokenValid || statusResp.Data.Expired {
		t.Fatalf("unexpected wrong-token status: %+v", statusResp.Data)
	}

	// Valid token status check
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status?token="+token, nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatal(err)
	}
	if !statusResp.Data.TokenValid {
		t.Fatalf("expected token_valid=true, got %+v", statusResp.Data)
	}

	// Wrong token submit rejected with 403
	badBody, _ := json.Marshal(map[string]string{
		"token":    "wrong-token",
		"email":    "admin@example.com",
		"password": "StrongPassword-2026!",
		"preset":   "blog",
	})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodPost, "/api/v1/admin/setup", badBody))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong token POST status = %d, want 403", rec.Code)
	}

	// Valid token submit creates admin, copies a preset this server supports, sets session cookie
	goodBody, _ := json.Marshal(map[string]string{
		"token":    token,
		"email":    "founder@example.com",
		"password": "Amber-River7!Cedar",
		"preset":   "minimal",
	})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodPost, "/api/v1/admin/setup", goodBody))
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid setup POST status = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	var hasSession bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookieName && c.Value != "" {
			hasSession = true
		}
	}
	if !hasSession {
		t.Fatalf("expected %s cookie after setup", auth.SessionCookieName)
	}
	if _, err := os.Stat(filepath.Join(app.cfg.ContentTypesDir, "site_settings.yaml")); err != nil {
		t.Fatalf("expected minimal preset content type site_settings.yaml to be created: %v", err)
	}

	// Replay protection: both status and POST return 410 Gone
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status?token="+token, nil))
	if rec.Code != http.StatusGone {
		t.Fatalf("status after completion = %d, want 410", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodPost, "/api/v1/admin/setup", goodBody))
	if rec.Code != http.StatusGone {
		t.Fatalf("replay POST after completion = %d, want 410", rec.Code)
	}
}

func TestFirstRunSetupExpiredTokenAndExistingAdmin(t *testing.T) {
	app, handler, token := newTestSetupApp(t, false)
	future := time.Now().UTC().Add(20 * time.Minute)
	app.setupState.now = func() time.Time { return future }

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status?token="+token, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"expired":true`) {
		t.Fatalf("expected expired=true in status, got %d %s", rec.Code, rec.Body.String())
	}

	body, _ := json.Marshal(map[string]string{
		"token":    token,
		"email":    "founder@example.com",
		"password": "StrongPassword-2026!",
	})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodPost, "/api/v1/admin/setup", body))
	if rec.Code != http.StatusGone {
		t.Fatalf("expired token POST = %d, want 410", rec.Code)
	}

	// Existing admin disables setup permanently
	existingApp, existingHandler, existingToken := newTestSetupApp(t, true)
	if existingApp.setupState != nil || existingToken != "" {
		t.Fatalf("expected no setup token when admin already exists")
	}
	rec = httptest.NewRecorder()
	existingHandler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status", nil))
	if rec.Code != http.StatusGone {
		t.Fatalf("status with existing admin = %d, want 410", rec.Code)
	}
}

func TestFirstRunSetupRateLimit(t *testing.T) {
	_, handler, token := newTestSetupApp(t, false)
	for i := 0; i < 10; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status?token="+token, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200", i+1, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status?token="+token, nil))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("11th request status = %d, want 429", rec.Code)
	}
}

func TestSetupPresetsFollowScaffoldRegistry(t *testing.T) {
	app, handler, token := newTestSetupApp(t, false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status?token="+token, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var status struct {
		Data struct {
			ContentTypesPresent bool `json:"content_types_present"`
			Presets             []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
			} `json:"presets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Data.ContentTypesPresent {
		t.Fatalf("fresh setup should report content_types_present=false")
	}
	got := map[string]bool{}
	for _, option := range status.Data.Presets {
		if option.ID == "" || option.Label == "" {
			t.Fatalf("preset missing id or label: %+v", option)
		}
		preset, err := scaffold.Lookup(option.ID)
		if err != nil || !app.setupPresetSupported(preset) {
			t.Fatalf("wizard offered preset %q that this server cannot apply: %+v (err=%v)", option.ID, option, err)
		}
		got[option.ID] = true
	}
	// This test server only enables core/auth/pages/media/site/collections.
	for _, want := range []string{"minimal", "corporate", "docs", "boutique", "restaurant", "saas"} {
		if !got[want] {
			t.Fatalf("setup status is missing supported preset %q (got %v)", want, got)
		}
	}
	for _, unsupported := range []string{"commerce", "crm", "erp-lite", "blog", "news", "tr-news"} {
		if got[unsupported] {
			t.Fatalf("setup status offered %q although its modules/config are not enabled (got %v)", unsupported, got)
		}
	}

	// A preset that needs a module or config this server does not have must be
	// rejected instead of quietly applying only its content types.
	body, _ := json.Marshal(map[string]string{
		"token":    token,
		"email":    "founder@example.com",
		"password": "Amber-River7!Cedar",
		"preset":   "commerce",
	})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodPost, "/api/v1/admin/setup", body))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unsupported preset = %d, want 422 (%s)", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(app.cfg.ContentTypesDir, "categories.yaml")); err == nil {
		t.Fatalf("unsupported commerce preset copied content types without enabling its module")
	}

	// An existing project with content types must not be offered or accept a
	// second preset that would mix two domains' schemas.
	existingDir := app.cfg.ContentTypesDir
	if err := os.MkdirAll(existingDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existingDir, "accounts.yaml"), []byte("id: accounts\nlabel: Accounts\nfields:\n  - {id: name, label: Name, kind: text}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodGet, "/api/v1/admin/setup/status?token="+token, nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.Data.ContentTypesPresent || len(status.Data.Presets) != 0 {
		t.Fatalf("expected content_types_present=true and no presets, got present=%v presets=%+v", status.Data.ContentTypesPresent, status.Data.Presets)
	}
	body, _ = json.Marshal(map[string]string{
		"token":    token,
		"email":    "founder@example.com",
		"password": "Amber-River7!Cedar",
		"preset":   "crm",
	})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, csrfRequest(http.MethodPost, "/api/v1/admin/setup", body))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("preset on existing project = %d, want 422 (%s)", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(existingDir, "companies.yaml")); err == nil {
		t.Fatalf("crm preset content type leaked into existing project")
	}
}
