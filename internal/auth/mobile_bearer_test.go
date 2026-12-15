package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	authstore "github.com/hydrohq/hydrogo/internal/auth/sqlstore"
	"github.com/hydrohq/hydrogo/internal/router"
)

func TestMobileBearerMiddlewareAdminDevicesAndReuseAudit(t *testing.T) {
	db, dialect := setupTestDB(t)
	users := authstore.NewUserStore(db, dialect)
	sessions := authstore.NewSessionStore(db, dialect)
	mobile := auth.NewMobileAuthService(db, dialect)
	authSvc := auth.NewAuthService(users, sessions, mobile, auth.DefaultArgon2Params)
	authSvc.SetMobileService(mobile)

	editor, err := authSvc.CreateUser(context.Background(), "mob-editor@example.test", "correct horse battery staple", auth.RoleEditor)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := authSvc.CreateUser(context.Background(), "mob-admin@example.test", "correct horse battery staple", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	adminCookieTok, _, err := authSvc.CreateSession(context.Background(), admin.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	auditRec := &mobileAuditRecorder{}
	mobHTTP := auth.MobileHTTPHandler{Auth: authSvc, Mobile: mobile, Audit: auditRec}
	admHTTP := auth.HTTPHandler{Service: authSvc, Audit: auditRec}

	mux := http.NewServeMux()
	mw := auth.Middleware(authSvc, false)
	for _, rt := range mobHTTP.RouterRoutes() {
		mux.Handle(rt.Pattern, mw(rt.Handler))
	}
	requireAuth := func(next http.Handler) http.Handler {
		authorizer := auth.Authorizer()
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !authorizer(r) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	for _, rt := range admHTTP.RouterRoutes() {
		if rt.Access == router.Protected {
			mux.Handle(rt.Pattern, mw(requireAuth(rt.Handler)))
		} else {
			mux.Handle(rt.Pattern, mw(rt.Handler))
		}
	}

	// 1. Login via /api/v1/auth/mobile/login
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/mobile/login", bytes.NewBufferString(`{"email":"mob-editor@example.test","password":"correct horse battery staple","device_id":"ios-42","device_name":"iPhone 16","platform":"ios"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	mux.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("mobile login status = %d: %s", loginRec.Code, loginRec.Body.String())
	}
	var pair auth.TokenPair
	if err := json.Unmarshal(loginRec.Body.Bytes(), &pair); err != nil {
		t.Fatal(err)
	}

	// 2. Bearer mat_ authenticates onto protected /api/v1/admin/account/devices with PrincipalMobile.
	selfDevReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/account/devices", nil)
	selfDevReq.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	selfDevRec := httptest.NewRecorder()
	mux.ServeHTTP(selfDevRec, selfDevReq)
	if selfDevRec.Code != http.StatusOK {
		t.Fatalf("self account devices with mat_ = %d: %s", selfDevRec.Code, selfDevRec.Body.String())
	}
	var devResp struct {
		Data struct {
			Devices []auth.DeviceSessionSummary `json:"devices"`
		} `json:"data"`
	}
	if err := json.Unmarshal(selfDevRec.Body.Bytes(), &devResp); err != nil {
		t.Fatal(err)
	}
	if len(devResp.Data.Devices) != 1 || !devResp.Data.Devices[0].IsCurrent {
		t.Fatalf("expected 1 current device, got %+v", devResp.Data.Devices)
	}

	// 3. Invalid mat_ Bearer token must NOT fall back to an attached admin session cookie.
	badBearerReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/account/devices", nil)
	badBearerReq.Header.Set("Authorization", "Bearer mat_invalid_token_value")
	badBearerReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: adminCookieTok})
	badBearerRec := httptest.NewRecorder()
	mux.ServeHTTP(badBearerRec, badBearerReq)
	if badBearerRec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid mat_ fell back to session cookie: got %d", badBearerRec.Code)
	}

	// 4. Non-admin viewer/editor cannot inspect another user's devices.
	denyAdminReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users/"+admin.ID+"/devices", nil)
	denyAdminReq.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	denyAdminRec := httptest.NewRecorder()
	mux.ServeHTTP(denyAdminRec, denyAdminReq)
	if denyAdminRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin user devices read, got %d", denyAdminRec.Code)
	}

	// 5. Admin inspects and revokes editor's device via /api/v1/admin/users/{id}/devices.
	adminListReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users/"+editor.ID+"/devices", nil)
	adminListReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: adminCookieTok})
	adminListRec := httptest.NewRecorder()
	mux.ServeHTTP(adminListRec, adminListReq)
	if adminListRec.Code != http.StatusOK {
		t.Fatalf("admin list user devices = %d: %s", adminListRec.Code, adminListRec.Body.String())
	}

	// 6. Refresh token rotation and reuse audit detection.
	refReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/mobile/refresh", bytes.NewBufferString(`{"refresh_token":"`+pair.RefreshToken+`"}`))
	refReq.Header.Set("Content-Type", "application/json")
	refRec := httptest.NewRecorder()
	mux.ServeHTTP(refRec, refReq)
	if refRec.Code != http.StatusOK {
		t.Fatalf("refresh 1 = %d: %s", refRec.Code, refRec.Body.String())
	}
	var rotated auth.TokenPair
	if err := json.Unmarshal(refRec.Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}

	// Replay old refresh token outside the retry grace window -> 401 +
	// mobile_auth.token_reused audit + entire family revoked!
	staleRevokedAt := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	if _, err := db.ExecContext(context.Background(), `UPDATE mobile_device_sessions SET revoked_at = ? WHERE refresh_token_hash = ?`, staleRevokedAt, tokenHashForTest(pair.RefreshToken)); err != nil {
		t.Fatalf("age old refresh session: %v", err)
	}
	reuseReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/mobile/refresh", bytes.NewBufferString(`{"refresh_token":"`+pair.RefreshToken+`"}`))
	reuseReq.Header.Set("Content-Type", "application/json")
	reuseRec := httptest.NewRecorder()
	mux.ServeHTTP(reuseRec, reuseReq)
	if reuseRec.Code != http.StatusUnauthorized {
		t.Fatalf("reused refresh expected 401, got %d", reuseRec.Code)
	}
	if !slices.Contains(auditRec.actions, "mobile_auth.token_reused") {
		t.Fatalf("expected mobile_auth.token_reused audit, got %v", auditRec.actions)
	}

	// Rotated access token must now also be revoked because family was killed on reuse.
	revokedReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/account/devices", nil)
	revokedReq.Header.Set("Authorization", "Bearer "+rotated.AccessToken)
	revokedRec := httptest.NewRecorder()
	mux.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after family revocation, got %d", revokedRec.Code)
	}
}
