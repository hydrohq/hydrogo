package transport_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/push"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/members"
	"github.com/hydrohq/hydrogo/modules/members/transport"
)

func findRouteHandler(t *testing.T, handler transport.Handler, pattern string) http.Handler {
	t.Helper()
	for _, route := range handler.Routes() {
		if route.Pattern == pattern {
			return route.Handler
		}
	}
	t.Fatalf("route %q not found", pattern)
	return nil
}

func withAdminUser(r *http.Request) *http.Request {
	return r.WithContext(auth.WithUser(r.Context(), &auth.User{
		ID:     "admin-1",
		Role:   auth.RoleAdmin,
		Active: true,
	}))
}

func TestAdminMemberCRUDAndSessionRevoke(t *testing.T) {
	ctx := context.Background()
	memberStore := newMemoryMemberStore()
	sessions := newMemorySessionStore()
	svc := members.Service{Members: memberStore, Sessions: sessions, ArgonParams: auth.DefaultArgon2Params}
	handler := transport.Handler{Service: svc}

	createH := findRouteHandler(t, handler, "POST "+transport.AdminBasePath)
	updateH := findRouteHandler(t, handler, "PATCH "+transport.AdminBasePath+"/{id}")
	verifyH := findRouteHandler(t, handler, "POST "+transport.AdminBasePath+"/{id}/verify-email")
	revokeAllH := findRouteHandler(t, handler, "POST "+transport.AdminBasePath+"/{id}/sessions/revoke-all")
	deleteH := findRouteHandler(t, handler, "DELETE "+transport.AdminBasePath+"/{id}")

	// Unauthorized without admin user
	rec := httptest.NewRecorder()
	createH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, transport.AdminBasePath, strings.NewReader(`{"email":"x@example.test","password":"Strong-Password!2026"}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauth create status=%d, want 403", rec.Code)
	}

	// Invalid email, weak password, and malformed JSON rejected
	rec = httptest.NewRecorder()
	req := withAdminUser(httptest.NewRequest(http.MethodPost, transport.AdminBasePath, strings.NewReader(`{"email":"not-an-email","password":"Strong-Password!2026"}`)))
	req.Header.Set("Content-Type", "application/json")
	createH.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad email create status=%d, want 400 body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodPost, transport.AdminBasePath, strings.NewReader(`{"email":"weak@example.test","password":"123"}`)))
	req.Header.Set("Content-Type", "application/json")
	createH.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("weak pw create status=%d, want 400 body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodPost, transport.AdminBasePath, strings.NewReader(`{bad-json`)))
	req.Header.Set("Content-Type", "application/json")
	createH.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json create status=%d, want 400", rec.Code)
	}

	// Valid create
	active := true
	verified := false
	body, _ := json.Marshal(map[string]any{
		"email":          "member@example.test",
		"password":       "Strong-Password!2026",
		"active":         active,
		"email_verified": verified,
	})
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodPost, transport.AdminBasePath, bytes.NewReader(body)))
	req.Header.Set("Content-Type", "application/json")
	createH.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status=%d, want 201 body=%s", rec.Code, rec.Body.String())
	}

	created, err := memberStore.GetByEmail(ctx, "member@example.test")
	if err != nil {
		t.Fatalf("created member missing: %v", err)
	}

	// Duplicate email returns 409
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodPost, transport.AdminBasePath, bytes.NewReader(body)))
	req.Header.Set("Content-Type", "application/json")
	createH.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate create status=%d, want 409", rec.Code)
	}

	// Verify email endpoint
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodPost, transport.AdminBasePath+"/"+created.ID+"/verify-email", nil))
	req.SetPathValue("id", created.ID)
	verifyH.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify-email status=%d, want 200 body=%s", rec.Code, rec.Body.String())
	}

	// Create session and test update deactivation revokes all sessions
	tok, _, err := svc.CreateSession(ctx, created.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodPatch, transport.AdminBasePath+"/"+created.ID, strings.NewReader(`{"active":false,"email":"updated@example.test","password":"AnotherStrong!Password1"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", created.ID)
	updateH.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status=%d, want 200 body=%s", rec.Code, rec.Body.String())
	}
	if _, _, err := svc.ValidateSession(ctx, tok); err == nil {
		t.Fatal("expected session revoked after deactivation")
	}

	// Empty update payload returns 422 validation error
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodPatch, transport.AdminBasePath+"/"+created.ID, strings.NewReader(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", created.ID)
	updateH.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty update status=%d, want 422", rec.Code)
	}

	// Revoke all sessions
	tok2, _, err := svc.CreateSession(ctx, created.ID, "ua2", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodPost, transport.AdminBasePath+"/"+created.ID+"/sessions/revoke-all", nil))
	req.SetPathValue("id", created.ID)
	revokeAllH.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke-all status=%d, want 204", rec.Code)
	}
	if _, _, err := svc.ValidateSession(ctx, tok2); err == nil {
		t.Fatal("expected session revoked after revoke-all")
	}

	// Delete member + missing member 404
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodDelete, transport.AdminBasePath+"/"+created.ID, nil))
	req.SetPathValue("id", created.ID)
	deleteH.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status=%d, want 200 body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = withAdminUser(httptest.NewRequest(http.MethodDelete, transport.AdminBasePath+"/nonexistent", nil))
	req.SetPathValue("id", "nonexistent")
	deleteH.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing status=%d, want 404", rec.Code)
	}
}

func TestMemberLogoutChangeEmailOrdersAndMobilePush(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "member-push.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	hash, err := auth.HashPassword("Amber-River7!Cedar", auth.DefaultArgon2Params)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx, `INSERT INTO members (id,email,password_hash,active,created_at,updated_at) VALUES (?,?,?,?,?,?)`, "member-push-1", "user@example.test", hash, 1, now, now); err != nil {
		t.Fatal(err)
	}

	memberStore := newMemoryMemberStore()
	mem := &members.Member{ID: "member-push-1", Email: "user@example.test", PasswordHash: hash, Active: true}
	memberStore.members[mem.ID] = mem
	memberStore.byEmail[mem.Email] = mem
	sessions := newMemorySessionStore()
	svc := members.Service{Members: memberStore, Sessions: sessions, ArgonParams: auth.DefaultArgon2Params}
	tok, _, err := svc.CreateSession(ctx, mem.ID, "browser", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	pushDisp := &push.Dispatcher{Repository: &memoryPushRepo{}}
	handler := transport.Handler{
		Service: svc,
		Mobile:  &members.MobileAuthService{DB: db, Dialect: database.SQLite},
		Orders:  mobileOrderReaderStub{},
		DB:      db,
		Push:    pushDisp,
	}

	mux := http.NewServeMux()
	for _, route := range handler.Routes() {
		mux.Handle(route.Pattern, route.Handler)
	}

	// Obtain real mobile bearer token via login
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/mobile/member/auth/login", strings.NewReader(`{"email":"user@example.test","password":"Amber-River7!Cedar","device_id":"d1","device_name":"Phone","platform":"ios"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	mux.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("mobile login status=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	var pair auth.TokenPair
	if err := json.NewDecoder(loginRec.Body).Decode(&pair); err != nil {
		t.Fatal(err)
	}

	// Member browser orders: authorized vs missing cookie
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/member/orders", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("orders without cookie status=%d, want 503", rec.Code)
	}
	ordersReq := httptest.NewRequest(http.MethodGet, "/member/orders", nil)
	ordersReq.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, ordersReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "order-1") {
		t.Fatalf("orders status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Change email (wrong password -> 401, valid form -> 200)
	badForm := url.Values{"new_email": {"next@example.test"}, "current_password": {"wrong-password"}}
	req := httptest.NewRequest(http.MethodPost, "/member/email", strings.NewReader(badForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("change email bad password status=%d, want 401", rec.Code)
	}
	form := url.Values{"new_email": {"next@example.test"}, "current_password": {"Amber-River7!Cedar"}}
	req = httptest.NewRequest(http.MethodPost, "/member/email", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("change email status=%d, want 200 body=%s", rec.Code, rec.Body.String())
	}
	memberStore.byEmail["next@example.test"] = mem

	// Browser login (invalid password -> 401, valid -> 200)
	badLogin := httptest.NewRequest(http.MethodPost, "/member/login", strings.NewReader(`{"email":"next@example.test","password":"WrongPassword!"}`))
	badLogin.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, badLogin)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status=%d, want 401", rec.Code)
	}
	goodLogin := httptest.NewRequest(http.MethodPost, "/member/login", strings.NewReader(`{"email":"next@example.test","password":"Amber-River7!Cedar"}`))
	goodLogin.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, goodLogin)
	if rec.Code != http.StatusOK {
		t.Fatalf("good login status=%d, want 200 body=%s", rec.Code, rec.Body.String())
	}

	// Admin stats, detail, list, and export (CSV + invalid format)
	for _, tc := range []struct {
		path string
		want int
	}{
		{transport.AdminBasePath + "/stats", http.StatusOK},
		{transport.AdminBasePath + "/" + mem.ID, http.StatusOK},
		{transport.AdminBasePath + "/missing-id", http.StatusNotFound},
		{transport.AdminBasePath + "?status=bad", http.StatusBadRequest},
		{transport.AdminBasePath + "/export?format=csv", http.StatusOK},
		{transport.AdminBasePath + "/export?format=xml", http.StatusBadRequest},
	} {
		req = withAdminUser(httptest.NewRequest(http.MethodGet, tc.path, nil))
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("GET %s status=%d, want %d body=%s", tc.path, rec.Code, tc.want, rec.Body.String())
		}
	}

	// Mobile push subscribe validation + happy path + unsubscribe
	req = httptest.NewRequest(http.MethodPost, "/api/v1/mobile/member/push/subscription", strings.NewReader(`{"token":""}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty push token subscribe status=%d, want 400", rec.Code)
	}

	const validPushToken = "fcm-device-token-1234567890"
	req = httptest.NewRequest(http.MethodPost, "/api/v1/mobile/member/push/subscription", strings.NewReader(`{"token":"`+validPushToken+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("push subscribe status=%d, want 204 body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/mobile/member/push/subscription", strings.NewReader(`{"token":"`+validPushToken+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("push unsubscribe status=%d, want 204 body=%s", rec.Code, rec.Body.String())
	}

	// Admin XLSX export path
	req = withAdminUser(httptest.NewRequest(http.MethodGet, transport.AdminBasePath+"/export?format=xlsx", nil))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("xlsx export status=%d, want 200", rec.Code)
	}

	// Mobile orders with active bearer token
	for _, p := range []string{"/api/v1/mobile/member/orders?limit=10", "/api/v1/mobile/member/orders/order-1"} {
		req = httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200 body=%s", p, rec.Code, rec.Body.String())
		}
	}

	// Mobile revoke-all
	req = httptest.NewRequest(http.MethodPost, "/api/v1/mobile/member/auth/revoke-all", nil)
	req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("mobile revoke-all status=%d, want 204", rec.Code)
	}

	// Change password (wrong current -> 401, valid -> 200)
	badPw := httptest.NewRequest(http.MethodPost, "/member/password", strings.NewReader(`{"current_password":"wrong","new_password":"New-Strong-Password!2027"}`))
	badPw.Header.Set("Content-Type", "application/json")
	badPw.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, badPw)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad password change status=%d, want 401", rec.Code)
	}
	goodPw := httptest.NewRequest(http.MethodPost, "/member/password", strings.NewReader(`{"current_password":"Amber-River7!Cedar","new_password":"New-Strong-Password!2027"}`))
	goodPw.Header.Set("Content-Type", "application/json")
	goodPw.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, goodPw)
	if rec.Code != http.StatusOK {
		t.Fatalf("good password change status=%d, want 200 body=%s", rec.Code, rec.Body.String())
	}

	// Member profile and unauthenticated self-delete guard
	req = httptest.NewRequest(http.MethodGet, "/member/me", nil)
	req.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /member/me status=%d, want 200", rec.Code)
	}
	// Unauthenticated member browser endpoint guards
	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/member/me", http.StatusUnauthorized},
		{http.MethodPost, "/member/password", http.StatusUnauthorized},
		{http.MethodPost, "/member/email", http.StatusUnauthorized},
		{http.MethodPost, "/member/delete", http.StatusUnauthorized},
		{http.MethodPost, "/member/logout", http.StatusNoContent},
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.want {
			t.Fatalf("%s %s unauth status=%d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}

	// Browser logout clears cookie and revokes session
	req = httptest.NewRequest(http.MethodPost, "/member/logout", nil)
	req.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d, want 204", rec.Code)
	}
	if _, _, err := svc.ValidateSession(ctx, tok); err == nil {
		t.Fatal("expected session revoked after logout")
	}

	// Self-delete soft-deactivates the member and revokes both browser and mobile sessions
	loginReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/mobile/member/auth/login", strings.NewReader(`{"email":"next@example.test","password":"New-Strong-Password!2027","device_id":"d2","device_name":"Phone 2","platform":"ios"}`))
	loginReq2.Header.Set("Content-Type", "application/json")
	loginRec2 := httptest.NewRecorder()
	mux.ServeHTTP(loginRec2, loginReq2)
	if loginRec2.Code != http.StatusOK {
		t.Fatalf("second mobile login status=%d body=%s", loginRec2.Code, loginRec2.Body.String())
	}
	var pair2 auth.TokenPair
	if err := json.NewDecoder(loginRec2.Body).Decode(&pair2); err != nil {
		t.Fatal(err)
	}
	tok3, _, err := svc.CreateSession(ctx, mem.ID, "browser-3", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/member/delete", nil)
	req.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok3})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /member/delete status=%d, want 200 body=%s", rec.Code, rec.Body.String())
	}
	if _, _, err := svc.ValidateSession(ctx, tok3); err == nil {
		t.Fatal("expected session revoked after self-delete")
	}
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/mobile/member/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+pair2.AccessToken)
	meRec := httptest.NewRecorder()
	mux.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected mobile bearer token revoked after self-delete, got status=%d body=%s", meRec.Code, meRec.Body.String())
	}

	// Rate-limiting on /member/delete returns 429
	memRL := &members.Member{ID: "member-rl", Email: "rl@example.test", PasswordHash: hash, Active: true}
	memberStore.members[memRL.ID] = memRL
	memberStore.byEmail[memRL.Email] = memRL
	tokRL, _, err := svc.CreateSession(ctx, memRL.ID, "browser-rl", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rlHandler := transport.Handler{Service: svc, Limiter: denyAllLimiter{}}
	rlMux := http.NewServeMux()
	for _, route := range rlHandler.Routes() {
		rlMux.Handle(route.Pattern, route.Handler)
	}
	req = httptest.NewRequest(http.MethodPost, "/member/delete", nil)
	req.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tokRL})
	rec = httptest.NewRecorder()
	rlMux.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited /member/delete status=%d, want 429", rec.Code)
	}
}

type denyAllLimiter struct{}

func (denyAllLimiter) Allow(string) bool { return false }

type memoryPushRepo struct {
	subs map[string]push.Subscription
}

func (r *memoryPushRepo) Save(_ context.Context, sub push.Subscription) error {
	if r.subs == nil {
		r.subs = map[string]push.Subscription{}
	}
	r.subs[sub.ID] = sub
	return nil
}

func (r *memoryPushRepo) Delete(_ context.Context, id, _ string, _ push.Platform, _ string) error {
	delete(r.subs, id)
	return nil
}

func (r *memoryPushRepo) List(_ context.Context, userID string, p push.Platform) ([]push.Subscription, error) {
	var out []push.Subscription
	for _, sub := range r.subs {
		if sub.UserID == userID && sub.Platform == p {
			out = append(out, sub)
		}
	}
	return out, nil
}

func (r *memoryPushRepo) Disable(_ context.Context, id string) error {
	delete(r.subs, id)
	return nil
}
