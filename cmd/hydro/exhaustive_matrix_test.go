package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/hydrohq/hydrogo/internal/auth"
	authstore "github.com/hydrohq/hydrogo/internal/auth/sqlstore"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/testdb"
	"github.com/hydrohq/hydrogo/modules/members"
)

var routeParamPattern = regexp.MustCompile(`\{[^}]+\}`)

var exhaustiveModules = []string{
	"pages", "news", "media", "site", "members",
	"forms", "analytics", "search", "collections",
	"realtime", "push", "ai", "commerce", "ledger",
	"workflows", "mcp",
}

type matrixActor struct {
	name          string
	cookieName    string
	cookieValue   string
	bearerToken   string
	isStaff       bool
	isAdmin       bool
	isScopedSA    bool
	role          auth.Role
	grantedPerms  map[string]bool
	sessionToken  string
	disposableTok string
}

func copyPackYAML(t *testing.T, srcDir, dstDir string) {
	t.Helper()
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		t.Fatalf("read pack dir %s: %v", srcDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(srcDir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		dst := filepath.Join(dstDir, entry.Name())
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}
}

func newExhaustiveMatrixServer(t *testing.T) (*serveApp, *httptest.Server, []router.Route) {
	t.Helper()
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HYDRO_PUSH_VAPID_PRIVATE_KEY", priv)
	t.Setenv("HYDRO_PUSH_VAPID_PUBLIC_KEY", pub)
	t.Setenv("HYDRO_PUSH_VAPID_SUBJECT", "mailto:matrix@example.test")
	t.Setenv("HYDRO_AI_ENABLED", "true")
	t.Setenv("HYDRO_AI_ENDPOINT", "https://ai.example.test/v1/chat/completions")
	t.Setenv("HYDRO_AI_API_KEY", "matrix-test-only")
	t.Setenv("HYDRO_AI_MODEL", "matrix-test")
	root := t.TempDir()
	ctDir := filepath.Join(root, "content-types")
	if err := os.MkdirAll(ctDir, 0o750); err != nil {
		t.Fatal(err)
	}
	copyPackYAML(t, filepath.Join("..", "..", "examples", "packs", "erp-lite", "content-types"), ctDir)
	copyPackYAML(t, filepath.Join("..", "..", "examples", "packs", "crm-core", "content-types"), ctDir)

	cfg := config.Config{
		Profile: "compact",
		HTTP:    config.HTTP{Address: "127.0.0.1:0"},
		Database: config.Database{
			Dialect: database.SQLite,
			DSN:     filepath.Join(root, "matrix.sqlite"),
		},
		Media:           config.Media{Dir: filepath.Join(root, "media")},
		ContentTypesDir: ctDir,
		WorkflowsDir:    filepath.Join(root, "workflows"),
		Modules:         exhaustiveModules,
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
	return app, ts, routes
}

func parseRoutePattern(pattern string) (method, rawPath string, ok bool) {
	parts := strings.SplitN(strings.TrimSpace(pattern), " ", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	method = strings.ToUpper(strings.TrimSpace(parts[0]))
	rawPath = strings.TrimSpace(parts[1])
	if !strings.HasPrefix(rawPath, "/") {
		return "", "", false
	}
	return method, rawPath, true
}

func concretizeRoutePath(rawPath string) (string, bool) {
	lower := strings.ToLower(rawPath)
	if strings.Contains(lower, "/realtime/stream") ||
		strings.Contains(lower, "/events/stream") ||
		strings.Contains(lower, "/ws") ||
		strings.Contains(lower, "/sse") ||
		strings.HasSuffix(lower, "/stream") ||
		strings.Contains(lower, "/mcp") && strings.Contains(lower, "sse") {
		return "", false
	}
	// Strip catch-all trailing slashes for static/SPA mounts
	if strings.HasSuffix(rawPath, "/") && rawPath != "/" {
		return rawPath, true
	}
	concrete := routeParamPattern.ReplaceAllStringFunc(rawPath, func(tok string) string {
		name := strings.Trim(tok, "{}")
		name = strings.TrimSuffix(name, "...")
		switch name {
		case "type", "collection", "content_type":
			return "invoices"
		case "action":
			return "unknown_action"
		case "conversion":
			return "to_invoice"
		case "provider":
			return "google"
		case "dialect":
			return "sqlite"
		case "path":
			return "sample"
		case "locale":
			return "en"
		default:
			return "nonexistent-id"
		}
	})
	return concrete, true
}

func isSessionKillingRoute(rawPath string) bool {
	return strings.Contains(rawPath, "/login") ||
		strings.Contains(rawPath, "/logout") ||
		strings.Contains(rawPath, "session/extend") ||
		strings.Contains(rawPath, "revoke-others") ||
		strings.Contains(rawPath, "revoke-all") ||
		strings.Contains(rawPath, "/password") ||
		strings.Contains(rawPath, "/reset-password") ||
		strings.Contains(rawPath, "/mfa/disable") ||
		strings.Contains(rawPath, "/restore") ||
		strings.Contains(rawPath, "/shutdown")
}

func isOptionalUnconfiguredRoute(rawPath string) bool {
	return strings.Contains(rawPath, "/erasure") ||
		strings.Contains(rawPath, "/mfa/") ||
		strings.Contains(rawPath, "/backups") ||
		strings.Contains(rawPath, "/ai/") ||
		strings.Contains(rawPath, "/copilot") ||
		strings.Contains(rawPath, "/oauth") ||
		strings.Contains(rawPath, "/updates") ||
		strings.Contains(rawPath, "/users/invites") ||
		strings.Contains(rawPath, "/notifications/digest") ||
		strings.Contains(rawPath, "/resend-verification") ||
		strings.Contains(rawPath, "/direct-upload") ||
		strings.Contains(rawPath, "/member/orders") ||
		strings.HasSuffix(rawPath, "/payment") ||
		strings.HasSuffix(rawPath, "/refund") ||
		strings.HasSuffix(rawPath, "/invoice") ||
		strings.Contains(rawPath, "/shipment") ||
		strings.Contains(rawPath, "/payments/") ||
		strings.Contains(rawPath, "/shipping/") ||
		strings.Contains(rawPath, "/invoices/")
}

func isStaticUIRoute(rawPath string) bool {
	return strings.HasPrefix(rawPath, "/admin") && !strings.HasPrefix(rawPath, "/api/") ||
		strings.HasPrefix(rawPath, "/assets/") ||
		rawPath == "/favicon.ico"
}

func isMutatingMethod(method string) bool {
	return method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete
}

func sendMatrixReq(client *http.Client, method, url string, actor matrixActor, body string, withCSRF bool) (int, string, error) {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return 0, "", err
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if actor.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+actor.bearerToken)
	} else if actor.cookieName != "" && actor.cookieValue != "" {
		req.AddCookie(&http.Cookie{Name: actor.cookieName, Value: actor.cookieValue})
		if withCSRF && isMutatingMethod(method) {
			tok, err := security.GenerateCSRFToken()
			if err != nil {
				return 0, "", err
			}
			req.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: tok})
			req.Header.Set(security.CSRFHeaderName, tok)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	buf, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	return resp.StatusCode, string(buf), nil
}

func checkNoLeak(t *testing.T, label, body string) {
	t.Helper()
	for _, needle := range []string{"password_hash", "goroutine ", "runtime/debug", "sql: "} {
		if strings.Contains(body, needle) {
			t.Errorf("%s leaked %q in response body", label, needle)
		}
	}
}

func TestExhaustiveRouteSecurityAndResilienceMatrix(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping heavy live matrix/journey test in -short mode; runs in nightly-qa")
	}
	app, ts, routes := newExhaustiveMatrixServer(t)
	ctx := context.Background()
	client := &http.Client{
		Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Seed staff users: viewer, editor, admin.
	seedStaff := func(email string, role auth.Role) (*auth.User, string) {
		u, err := app.authSvc.CreateUser(ctx, email, "Amber-River7!Cedar", role)
		if err != nil {
			t.Fatalf("create %s: %v", role, err)
		}
		tok, _, err := app.authSvc.CreateSession(ctx, u.ID, "matrix-test", "127.0.0.1", time.Hour)
		if err != nil {
			t.Fatalf("session %s: %v", role, err)
		}
		return u, tok
	}
	_, viewerTok := seedStaff("matrix-viewer@example.com", auth.RoleViewer)
	_, editorTok := seedStaff("matrix-editor@example.com", auth.RoleEditor)
	_, adminTok := seedStaff("matrix-admin@example.com", auth.RoleAdmin)

	// Seed narrow-scoped service account bearer token (only crm.leads.read).
	userStore := authstore.NewUserStore(app.db, app.cfg.Database.Dialect)
	saUser, err := app.authSvc.CreateServiceUser(ctx, "service+matrix@"+auth.ServiceAccountDomain, "Svc-Matrix9!Cedar", auth.RoleViewer)
	if err != nil {
		t.Fatalf("create service account: %v", err)
	}
	if err := userStore.ReplacePermissionOverrides(ctx, saUser.ID, map[string]bool{"crm.leads.read": true}); err != nil {
		t.Fatalf("grant sa perm: %v", err)
	}
	expires := time.Now().UTC().Add(time.Hour)
	saTok, _, err := app.authSvc.IssueAPIToken(ctx, saUser.ID, "service:matrix", auth.APITokenPersonal, nil, &expires)
	if err != nil {
		t.Fatalf("issue sa token: %v", err)
	}

	// Seed storefront/portal member session.
	mem, err := app.memberService.AdminCreateMember(ctx, "matrix-member@example.com", "Amber-River7!Cedar", true, true)
	if err != nil {
		t.Fatalf("create member: %v", err)
	}
	memTok, _, err := app.memberService.CreateSession(ctx, mem.ID, "matrix-test", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatalf("member session: %v", err)
	}

	actors := []matrixActor{
		{name: "anonymous"},
		{name: "member", cookieName: members.SessionCookieName, cookieValue: memTok},
		{name: "viewer", cookieName: auth.SessionCookieName, cookieValue: viewerTok, isStaff: true, role: auth.RoleViewer, sessionToken: viewerTok},
		{name: "editor", cookieName: auth.SessionCookieName, cookieValue: editorTok, isStaff: true, role: auth.RoleEditor, sessionToken: editorTok},
		{name: "scoped_sa", bearerToken: saTok, isStaff: true, isScopedSA: true, role: auth.RoleViewer, grantedPerms: map[string]bool{"crm.leads.read": true}},
		{name: "admin", cookieName: auth.SessionCookieName, cookieValue: adminTok, isStaff: true, isAdmin: true, role: auth.RoleAdmin, sessionToken: adminTok},
	}

	hostilePayloads := []string{
		`{broken-json`,
		`{"id":"' OR 1=1--","name":"<script>alert(1)</script>","title":"'; DROP TABLE users;--"}`,
		`{"path":"../../../../etc/passwd","slug":"..%2f..%2fetc%2fpasswd"}`,
		`[]`,
	}

	var testedRoutes, totalCases int
	for _, r := range routes {
		method, rawPath, ok := parseRoutePattern(r.Pattern)
		if !ok || isStaticUIRoute(rawPath) {
			continue
		}
		concretePath, ok := concretizeRoutePath(rawPath)
		if !ok || isSessionKillingRoute(rawPath) {
			continue
		}
		// Skip internal webhooks or MCP stream transport if not HTTP JSON API.
		if strings.HasPrefix(rawPath, "/api/v1/mcp") {
			continue
		}
		testedRoutes++
		targetURL := ts.URL + concretePath

		// Sub-matrix A: AuthZ across all 6 actors.
		for _, actor := range actors {
			code, body, err := sendMatrixReq(client, method, targetURL, actor, "", true)
			if err != nil {
				t.Errorf("[AuthZ] %s %s as %s request error: %v", method, concretePath, actor.name, err)
				continue
			}
			totalCases++
			label := method + " " + concretePath + " as " + actor.name
			checkNoLeak(t, label, body)

			if code >= 500 && !(code == http.StatusServiceUnavailable && isOptionalUnconfiguredRoute(rawPath)) {
				t.Errorf("[AuthZ] %s returned %d (expected <500): %.200s", label, code, body)
				continue
			}
			if r.Access == router.Protected {
				switch actor.name {
				case "anonymous":
					if code != http.StatusUnauthorized && code != http.StatusForbidden {
						t.Errorf("[AuthZ] protected %s allowed anonymous: %d", label, code)
					}
				case "member":
					if code != http.StatusUnauthorized && code != http.StatusForbidden {
						t.Errorf("[AuthZ] protected %s allowed portal member: %d", label, code)
					}
				case "viewer", "editor", "scoped_sa":
					u := &auth.User{Role: actor.role, Active: true, PermissionOverrides: actor.grantedPerms}
					if r.Permission != "" && !auth.Can(u, r.Permission) {
						if code != http.StatusForbidden {
							t.Errorf("[AuthZ] protected %s (perm=%s) expected 403 for %s, got %d", label, r.Permission, actor.name, code)
						}
					}
				case "admin":
					// Reject unexpected 401 except on re-auth credential change endpoints that verify current password.
					if code == http.StatusUnauthorized && !strings.HasSuffix(rawPath, "/me/credentials") {
						t.Errorf("[AuthZ] protected %s rejected admin with 401", label)
					}
				}
			}
		}

		// Sub-matrix B: CSRF enforcement on every mutating Protected route (cookie-auth admin without X-CSRF-Token).
		if r.Access == router.Protected && isMutatingMethod(method) {
			adminActor := actors[len(actors)-1]
			code, body, err := sendMatrixReq(client, method, targetURL, adminActor, `{}`, false)
			if err != nil {
				t.Errorf("[CSRF] %s %s request error: %v", method, concretePath, err)
			} else {
				totalCases++
				checkNoLeak(t, "CSRF "+method+" "+concretePath, body)
				if code != http.StatusForbidden {
					t.Errorf("[CSRF] %s %s without CSRF token returned %d (expected 403)", method, concretePath, code)
				}
			}
		}

		// Sub-matrix C: Adversarial / malformed payloads on every mutating route as admin (with CSRF).
		if isMutatingMethod(method) {
			adminActor := actors[len(actors)-1]
			for _, payload := range hostilePayloads {
				code, body, err := sendMatrixReq(client, method, targetURL, adminActor, payload, true)
				if err != nil {
					t.Errorf("[Payload] %s %s err: %v", method, concretePath, err)
					continue
				}
				totalCases++
				label := "Payload " + method + " " + concretePath
				checkNoLeak(t, label, body)
				if code >= 500 && !(code == http.StatusServiceUnavailable && isOptionalUnconfiguredRoute(rawPath)) {
					t.Errorf("[Payload] %s returned %d for %s: %.200s", label, code, payload, body)
				}
			}
		}
	}

	t.Logf("Exhaustive route matrix executed %d HTTP cases across %d live routes and %d actors", totalCases, testedRoutes, len(actors))
	if totalCases < 1000 {
		t.Fatalf("expected at least 1000 exhaustive cases, got %d", totalCases)
	}
}
