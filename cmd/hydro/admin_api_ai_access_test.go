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

	"github.com/hydrohq/hydrogo/internal/audit"
	"github.com/hydrohq/hydrogo/internal/auth"
	authstore "github.com/hydrohq/hydrogo/internal/auth/sqlstore"
	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestAdminAIAccessOverviewAndTokenRevoke(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "ai-access.db")
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	modules := enabledModuleSet([]string{"core", "auth", "workflows"})
	if err := database.ApplyMigrationsForModules(ctx, db, database.SQLite, migrations.FS, modules); err != nil {
		t.Fatal(err)
	}

	userStore := authstore.NewUserStore(db, database.SQLite)
	sessionStore := authstore.NewSessionStore(db, database.SQLite)
	apiTokenStore := authstore.NewAPITokenStore(db, database.SQLite)
	authSvc := auth.NewAuthService(userStore, sessionStore, nil, auth.DefaultArgon2Params)
	authSvc.SetAPITokenStore(apiTokenStore)

	adminUser, err := authSvc.CreateUser(ctx, "ai-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	editorUser, err := authSvc.CreateUser(ctx, "ai-editor@example.com", "Amber-River7!Cedar", auth.RoleEditor)
	if err != nil {
		t.Fatal(err)
	}

	plainKey, apiKey, err := authSvc.IssueAPIToken(ctx, adminUser.ID, "antigravity-read", auth.APITokenKey, []string{auth.ScopeRead}, nil)
	if err != nil {
		t.Fatal(err)
	}

	recorder := newAuditRecorder(db, database.SQLite, false)
	dr, ok := any(recorder).(audit.DetailRecorder)
	if !ok {
		t.Fatal("expected audit DetailRecorder")
	}
	if err := dr.RecordDetails(ctx, "content.create", "faq:faq_1", []byte(`{"actor_type":"ai_agent"}`), []byte(`{"actor_type":"ai_agent","title":"Hello"}`)); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Record(ctx, "login.succeeded", adminUser.ID); err != nil {
		t.Fatal(err)
	}

	app := &serveApp{
		ctx:           ctx,
		stop:          func() {},
		stderr:        &bytes.Buffer{},
		cfg:           config.Config{Profile: capacity.Compact, HTTP: config.HTTP{Address: "127.0.0.1:8080", PublicOrigin: "https://cms.example.com"}, Database: config.Database{Dialect: database.SQLite, DSN: dbPath}},
		db:            db,
		modules:       modules,
		authSvc:       authSvc,
		auditRecorder: recorder,
	}

	// Non-admin receives 403.
	editorRec := httptest.NewRecorder()
	app.adminAIAccessHandler(editorRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/ai-access", "", editorUser))
	if editorRec.Code != http.StatusForbidden {
		t.Fatalf("editor status = %d, want 403", editorRec.Code)
	}

	// Admin receives overview with configs, tools (including workflows), tokens (without hash), and filtered AI audit logs.
	overviewRec := httptest.NewRecorder()
	app.adminAIAccessHandler(overviewRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/ai-access", "", adminUser))
	if overviewRec.Code != http.StatusOK {
		t.Fatalf("admin status = %d: %s", overviewRec.Code, overviewRec.Body.String())
	}
	if strings.Contains(overviewRec.Body.String(), plainKey) {
		t.Fatal("plaintext token must never be serialized in overview response")
	}

	var resp struct {
		Data aiAccessOverview `json:"data"`
	}
	if err := json.NewDecoder(overviewRec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	ov := resp.Data
	if ov.EndpointURL != "https://cms.example.com/api/v1/mcp" || !ov.AuthRequired {
		t.Fatalf("unexpected endpoint/auth: %+v", ov)
	}
	for _, clientKey := range []string{"antigravity", "cursor", "claude_code", "claude_desktop"} {
		if strings.TrimSpace(ov.ClientConfigs[clientKey]) == "" {
			t.Fatalf("missing client config snippet for %s", clientKey)
		}
	}
	if len(ov.Tools) < 7 {
		t.Fatalf("expected workflow tools included, got %d tools", len(ov.Tools))
	}
	if len(ov.Tokens) != 1 || ov.Tokens[0].ID != apiKey.ID || ov.Tokens[0].Name != "antigravity-read" {
		t.Fatalf("unexpected tokens: %+v", ov.Tokens)
	}
	if len(ov.AuditEntries) != 1 || ov.AuditEntries[0].Action != "content.create" {
		t.Fatalf("expected strictly filtered AI audit entries, got %+v", ov.AuditEntries)
	}

	// Unknown token returns 404.
	missingReq := adminAPIRequest(http.MethodPost, "/api/v1/admin/ai-access/tokens/missing/revoke", "", adminUser)
	missingReq.SetPathValue("id", "missing")
	missingRec := httptest.NewRecorder()
	app.adminAIAccessRevokeTokenHandler(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("missing revoke status = %d, want 404", missingRec.Code)
	}

	// Revoke existing token -> 200 and invalidates subsequent bearer validation.
	revokeReq := adminAPIRequest(http.MethodPost, "/api/v1/admin/ai-access/tokens/"+apiKey.ID+"/revoke", "", adminUser)
	revokeReq.SetPathValue("id", apiKey.ID)
	revokeRec := httptest.NewRecorder()
	app.adminAIAccessRevokeTokenHandler(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d: %s", revokeRec.Code, revokeRec.Body.String())
	}
	if _, _, valErr := authSvc.ValidateAPIToken(ctx, plainKey); valErr == nil {
		t.Fatal("expected revoked token to fail ValidateAPIToken")
	}
}
