package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
	authstore "github.com/hydrohq/hydrogo/internal/auth/sqlstore"
	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/migrations"
	sitestore "github.com/hydrohq/hydrogo/modules/site/repository/sqlstore"
)

func TestConfiguredSocialOAuthZeroConfigAndProdGuard(t *testing.T) {
	t.Setenv("HYDRO_OAUTH_GOOGLE_CLIENT_ID", "gid-test")
	t.Setenv("HYDRO_OAUTH_GOOGLE_CLIENT_SECRET", "gsec-test")
	t.Setenv("HYDRO_OAUTH_GOOGLE_REDIRECT_URL", "")
	t.Setenv("HYDRO_OAUTH_STATE_KEY", "")

	dbPath := filepath.Join(t.TempDir(), "oauth.db")
	db, err := database.Open(context.Background(), database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	modules := enabledModuleSet([]string{"core", "auth", "site"})
	if err := database.ApplyMigrationsForModules(context.Background(), db, database.SQLite, migrations.FS, modules); err != nil {
		t.Fatal(err)
	}
	userStore := authstore.NewUserStore(db, database.SQLite)
	sessionStore := authstore.NewSessionStore(db, database.SQLite)
	authSvc := auth.NewAuthService(userStore, sessionStore, nil, auth.DefaultArgon2Params)

	// Non-prod: derives callback URL and ephemeral state key automatically
	handler, err := configuredSocialOAuth(db, database.SQLite, authSvc, nil, false, false, "", "0.0.0.0:8080", false, nil)
	if err != nil {
		t.Fatalf("expected 2-env-var dev OAuth setup to succeed, got: %v", err)
	}
	if handler == nil || handler.Providers["google"].RedirectURL != "http://127.0.0.1:8080/auth/oauth/google/callback" {
		t.Fatalf("unexpected google provider config: %+v", handler)
	}

	// Prod without HYDRO_OAUTH_STATE_KEY: must fail
	if _, err := configuredSocialOAuth(db, database.SQLite, authSvc, nil, true, false, "https://cms.example.com", "127.0.0.1:8080", true, nil); err == nil || !strings.Contains(err.Error(), "HYDRO_OAUTH_STATE_KEY") {
		t.Fatalf("expected HYDRO_OAUTH_STATE_KEY error in prod, got: %v", err)
	}
}

func TestAdminOAuthListToggleAndRuntimeEnforcement(t *testing.T) {
	t.Setenv("HYDRO_OAUTH_GOOGLE_CLIENT_ID", "gid-test")
	t.Setenv("HYDRO_OAUTH_GOOGLE_CLIENT_SECRET", "gsec-test")
	t.Setenv("HYDRO_OAUTH_GOOGLE_REDIRECT_URL", "")
	t.Setenv("HYDRO_OAUTH_STATE_KEY", strings.Repeat("s", 32))

	dbPath := filepath.Join(t.TempDir(), "oauth-admin.db")
	db, err := database.Open(context.Background(), database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	modules := enabledModuleSet([]string{"core", "auth", "site"})
	if err := database.ApplyMigrationsForModules(context.Background(), db, database.SQLite, migrations.FS, modules); err != nil {
		t.Fatal(err)
	}
	userStore := authstore.NewUserStore(db, database.SQLite)
	sessionStore := authstore.NewSessionStore(db, database.SQLite)
	authSvc := auth.NewAuthService(userStore, sessionStore, nil, auth.DefaultArgon2Params)
	adminUser, err := authSvc.CreateUser(context.Background(), "admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	rawSession, _, err := authSvc.CreateSession(context.Background(), adminUser.ID, "test", "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}

	socialOAuth, err := configuredSocialOAuth(db, database.SQLite, authSvc, nil, false, false, "", "127.0.0.1:8080", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	socialOAuth.AllowInsecureLocalhost = true

	app := &serveApp{
		ctx:           context.Background(),
		stop:          func() {},
		stderr:        &bytes.Buffer{},
		cfg:           config.Config{Profile: capacity.Compact, HTTP: config.HTTP{Address: "127.0.0.1:8080"}, Database: config.Database{Dialect: database.SQLite, DSN: dbPath}, Modules: []string{"core", "auth", "site"}},
		modules:       modules,
		db:            db,
		userStore:     userStore,
		sessionStore:  sessionStore,
		authSvc:       authSvc,
		siteStore:     sitestore.Store{Dialect: database.SQLite},
		auditRecorder: newAuditRecorder(db, database.SQLite, false),
		authHTTP:      auth.HTTPHandler{Service: authSvc, SocialOAuth: socialOAuth},
	}

	routes := append(app.authRoutes(), app.adminStudioRoutes()...)
	routes = append(routes, app.adminRoutes()...)
	handler := server.NewHandler(server.Config{
		Address: "127.0.0.1:8080",
		AuthSvc: authSvc,
		Routes:  routes,
	})

	authedReq := func(method, target string, body []byte) *http.Request {
		req := httptest.NewRequest(method, target, bytes.NewReader(body))
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: rawSession})
		if method != http.MethodGet {
			csrf := strings.Repeat("c", 64)
			req.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: csrf})
			req.Header.Set(security.CSRFHeaderName, csrf)
			req.Header.Set("Content-Type", "application/json")
		}
		return req
	}

	// Branding initially lists google
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/branding", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"google"`) {
		t.Fatalf("expected google in branding oauth_providers, got %d %s", rec.Code, rec.Body.String())
	}

	// OAuth start redirects when enabled
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/oauth/google/start", nil))
	if rec.Code != http.StatusFound && rec.Code != http.StatusSeeOther {
		t.Fatalf("expected redirect from OAuth start, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Toggle google off via admin API
	toggleOff, _ := json.Marshal(map[string]any{"provider": "google", "enabled": false})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, authedReq(http.MethodPut, "/api/v1/admin/auth/oauth", toggleOff))
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle off status = %d (%s)", rec.Code, rec.Body.String())
	}

	// Branding no longer lists google and start route returns 404
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/branding", nil))
	if strings.Contains(rec.Body.String(), `"google"`) {
		t.Fatalf("expected google removed from branding after toggle off, got %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/oauth/google/start", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 from disabled OAuth start, got %d", rec.Code)
	}
}
