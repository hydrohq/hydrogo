package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/testdb"
)

type e2eSession struct {
	userID    string
	email     string
	cookieVal string
	csrfToken string
}

type e2eEnv struct {
	t      *testing.T
	root   string
	ctDir  string
	wfDir  string
	app    *serveApp
	server *httptest.Server
	admin  e2eSession
	editor e2eSession
	viewer e2eSession
}

func newE2EEnv(t *testing.T, modules []string, setupFiles func(ctDir, wfDir string)) *e2eEnv {
	t.Helper()
	root := t.TempDir()
	ctDir := filepath.Join(root, "content-types")
	wfDir := filepath.Join(root, "workflows")
	if err := os.MkdirAll(ctDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wfDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if setupFiles != nil {
		setupFiles(ctDir, wfDir)
	}

	cfg := config.Config{
		Profile: "compact",
		HTTP:    config.HTTP{Address: "127.0.0.1:0"},
		Database: config.Database{
			Dialect: database.SQLite,
			DSN:     filepath.Join(root, "e2e.sqlite"),
		},
		Media:           config.Media{Dir: filepath.Join(root, "media")},
		ContentTypesDir: ctDir,
		WorkflowsDir:    wfDir,
		Modules:         modules,
		I18N:            config.I18N{Enabled: true, DefaultLocale: "en", Locales: []string{"en", "tr"}},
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
	}
	t.Cleanup(func() { _ = app.close() })

	testdb.Copy(t, cfg.Database.DSN)
	for _, step := range []func() error{
		app.openDatabase,
		app.initAuth,
		app.initOptionalModules,
		app.initMail,
		app.initPublicCaches,
		app.initMedia,
		app.initSite,
		app.initNews,
		app.initAdminStudio,
		app.initWorkflows,
		app.initStorefront,
		app.initFirstRunSetup,
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	app.initMetrics()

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

	env := &e2eEnv{
		t:      t,
		root:   root,
		ctDir:  ctDir,
		wfDir:  wfDir,
		app:    app,
		server: ts,
	}
	env.admin = env.createUserSession("e2e-admin@example.test", auth.RoleAdmin)
	env.editor = env.createUserSession("e2e-editor@example.test", auth.RoleEditor)
	env.viewer = env.createUserSession("e2e-viewer@example.test", auth.RoleViewer)
	return env
}

func (e *e2eEnv) createUserSession(email string, role auth.Role) e2eSession {
	e.t.Helper()
	u, err := e.app.authSvc.CreateUser(e.app.ctx, email, "Amber-River7!Cedar", role)
	if err != nil {
		e.t.Fatalf("create user %s: %v", email, err)
	}
	tok, _, err := e.app.authSvc.CreateSession(e.app.ctx, u.ID, "e2e-test", "127.0.0.1", time.Hour)
	if err != nil {
		e.t.Fatalf("create session %s: %v", email, err)
	}
	csrf, err := security.GenerateCSRFToken()
	if err != nil {
		e.t.Fatalf("generate csrf: %v", err)
	}
	return e2eSession{userID: u.ID, email: email, cookieVal: tok, csrfToken: csrf}
}

func (e *e2eEnv) req(method, path string, sess *e2eSession, body any, headers map[string]string) (int, []byte, http.Header) {
	e.t.Helper()
	var reader io.Reader
	hasContentType := false
	if raw, ok := body.([]byte); ok {
		reader = bytes.NewReader(raw)
	} else if str, ok := body.(string); ok {
		reader = bytes.NewReader([]byte(str))
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal %s %s: %v", method, path, err)
		}
		reader = bytes.NewReader(b)
		hasContentType = true
	}
	r, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if hasContentType {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	if sess != nil && sess.cookieVal != "" {
		r.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: sess.cookieVal}) // #nosec G124 -- test client request cookie
		if method != http.MethodGet && method != http.MethodHead && sess.csrfToken != "" {
			r.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: sess.csrfToken}) // #nosec G124 -- test client CSRF cookie
			r.Header.Set("X-CSRF-Token", sess.csrfToken)
		}
	}
	resp, err := e.server.Client().Do(r)
	if err != nil {
		e.t.Fatalf("do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		e.t.Fatalf("read %s %s: %v", method, path, err)
	}
	return resp.StatusCode, data, resp.Header
}

func e2eDataMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode data map: %v\nraw: %s", err, string(body))
	}
	return env.Data
}

func e2eDataSlice(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var env struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode data slice: %v\nraw: %s", err, string(body))
	}
	return env.Data
}

func e2eWriteFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}
