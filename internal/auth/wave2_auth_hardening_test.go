package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/testdb"
)

type wave2MobileRevoker struct {
	revokedUsers []string
}

func (s *wave2MobileRevoker) RevokeAllDevices(_ context.Context, userID string) error {
	s.revokedUsers = append(s.revokedUsers, userID)
	return nil
}

type wave2MFAStore struct {
	enabled bool
}

func (s wave2MFAStore) PutFactor(context.Context, database.Executor, string, []byte, bool) error {
	return nil
}
func (s wave2MFAStore) GetFactor(context.Context, database.Executor, string) ([]byte, bool, error) {
	return nil, s.enabled, nil
}
func (s wave2MFAStore) PutRecoveryCode(context.Context, database.Executor, string, string, string) error {
	return nil
}
func (s wave2MFAStore) ConsumeRecoveryCode(context.Context, database.Executor, string, string, time.Time) error {
	return ErrMFAInvalidCode
}

type wave2RecoveryStore struct {
	userID string
}

func (s *wave2RecoveryStore) CreateRecoveryToken(context.Context, database.Executor, string, string, string, string, time.Time, time.Time) error {
	return nil
}
func (s *wave2RecoveryStore) ConsumeRecoveryToken(context.Context, database.Executor, string, string, time.Time) (string, error) {
	return s.userID, nil
}

func TestMiddlewareSuppressesSessionCookieOnExplicitAuthHeader(t *testing.T) {
	user := &User{ID: "u-1", Email: "admin@example.com", Role: RoleAdmin, Active: true}
	svc := NewAuthService(httpUserRepo{user: user}, &httpSessionRepo{}, nil, DefaultArgon2Params)
	token, _, err := svc.CreateSession(context.Background(), user.ID, "test", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	var gotUser *User
	mw := Middleware(svc, false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = UserFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	// 1. Cookie alone authenticates.
	reqCookie := httptest.NewRequest(http.MethodGet, "/api/v1/admin/me", nil)
	reqCookie.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	mw.ServeHTTP(httptest.NewRecorder(), reqCookie)
	if gotUser == nil || gotUser.ID != user.ID {
		t.Fatalf("cookie alone should authenticate, got %v", gotUser)
	}

	// 2. Explicit invalid Authorization or X-API-Key header must suppress the cookie.
	for _, hdr := range [][2]string{
		{"Authorization", "Bearer not-a-hydro-token"},
		{"Authorization", "Bearer " + string(bytes.Repeat([]byte("a"), 64))},
		{"X-API-Key", "invalid"},
	} {
		gotUser = nil
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/me", nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
		req.Header.Set(hdr[0], hdr[1])
		mw.ServeHTTP(httptest.NewRecorder(), req)
		if gotUser != nil {
			t.Fatalf("%s=%q must suppress session cookie fallback, got user %s", hdr[0], hdr[1], gotUser.ID)
		}
	}
}

func TestMobileHTTPHandlerEnforcesMFARequiredRoles(t *testing.T) {
	ctx := context.Background()
	hash, err := HashPassword("Str0ng!Pass#2026", DefaultArgon2Params)
	if err != nil {
		t.Fatal(err)
	}
	user := &User{ID: "u-admin", Email: "admin@example.com", PasswordHash: hash, Role: RoleAdmin, Active: true}

	dbPath := filepath.Join(t.TempDir(), "mobile-mfa.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	svc := NewAuthService(httpUserRepo{user: user}, &httpSessionRepo{}, nil, DefaultArgon2Params)
	mobileSvc := NewMobileAuthService(db, database.SQLite)
	h := MobileHTTPHandler{
		Auth:             svc,
		Mobile:           mobileSvc,
		MFA:              &MFAService{Store: wave2MFAStore{enabled: false}},
		MFADB:            db,
		MFARequiredRoles: []Role{RoleAdmin},
	}

	body, _ := json.Marshal(map[string]string{
		"email":    "admin@example.com",
		"password": "Str0ng!Pass#2026",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mobile/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.login(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for MFA-required role without MFA enrolled, got %d: %s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("mfa_enrollment_required")) {
		t.Fatalf("expected mfa_enrollment_required code, got %s", rec.Body.String())
	}
}

func TestPasswordRecoveryResetRevokesMobileDevices(t *testing.T) {
	ctx := context.Background()
	revoker := &wave2MobileRevoker{}
	user := &User{ID: "u-rec", Email: "rec@example.com", Role: RoleEditor, Active: true}

	dbPath := filepath.Join(t.TempDir(), "recovery.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	rec := PasswordRecovery{
		Users:          httpUserRepo{user: user},
		Tokens:         &wave2RecoveryStore{userID: "u-rec"},
		Sessions:       &httpSessionRepo{},
		MobileSessions: revoker,
		ArgonParams:    DefaultArgon2Params,
	}
	if err := rec.Reset(ctx, db, "raw-token-123", "Str0ng!NewPass#2026"); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if len(revoker.revokedUsers) != 1 || revoker.revokedUsers[0] != "u-rec" {
		t.Fatalf("expected mobile devices revoked for u-rec, got %v", revoker.revokedUsers)
	}
}

func TestMobileAuthDeleteExpiredRemovesStaleRowsOnly(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "mobile-gc.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, `INSERT INTO users (id, email, password_hash, role, active, created_at, updated_at) VALUES ('u-gc', 'gc@example.com', 'hash', 'editor', 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	insertRow := func(id, dev string, revoked any, refreshExp time.Time) {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO mobile_device_sessions (id, user_id, device_id, device_name, platform, family_id, refresh_token_hash, access_token_hash, access_expires_at, refresh_expires_at, revoked_at, created_at, last_used_at)
			 VALUES (?, 'u-gc', ?, 'Phone', 'ios', ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, dev, "fam-"+id, "r-"+id, "a-"+id,
			now.Add(15*time.Minute).Format(time.RFC3339),
			refreshExp.Format(time.RFC3339),
			revoked,
			now.Format(time.RFC3339),
			now.Format(time.RFC3339),
		); err != nil {
			t.Fatal(err)
		}
	}
	insertRow("expired", "d1", nil, now.Add(-time.Hour))
	insertRow("old-revoked", "d2", now.Add(-time.Hour).Format(time.RFC3339), now.Add(time.Hour))
	insertRow("grace-revoked", "d3", now.Add(-5*time.Second).Format(time.RFC3339), now.Add(time.Hour))
	insertRow("live", "d4", nil, now.Add(time.Hour))

	svc := NewMobileAuthService(db, database.SQLite)
	deleted, err := svc.DeleteExpired(ctx, now)
	if err != nil {
		t.Fatalf("DeleteExpired failed: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("deleted = %d, want 2 (expired + old-revoked)", deleted)
	}
	var remaining int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mobile_device_sessions`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 2 {
		t.Fatalf("remaining = %d, want 2 (grace-revoked + live)", remaining)
	}
}

func TestJSONLoginResetsTarpitWithDecodedEmail(t *testing.T) {
	hash, err := HashPassword("Str0ng!Pass#2026", DefaultArgon2Params)
	if err != nil {
		t.Fatal(err)
	}
	user := &User{ID: "u-tp", Email: "user@example.com", PasswordHash: hash, Role: RoleEditor, Active: true}
	tarpit := security.NewTarpit(100, 15*time.Minute, 50*time.Millisecond, 500*time.Millisecond)
	svc := NewAuthService(httpUserRepo{user: user}, &httpSessionRepo{}, nil, DefaultArgon2Params)
	h := HTTPHandler{Service: svc, LoginTarpit: tarpit}

	// Fail twice via JSON to escalate the tarpit bucket for clientIP:user@example.com.
	badBody, _ := json.Marshal(map[string]string{"email": "user@example.com", "password": "wrong"})
	for i := 0; i < 2; i++ {
		badReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(badBody))
		badReq.Header.Set("Content-Type", "application/json")
		badReq.RemoteAddr = "198.51.100.7:1234"
		badRec := httptest.NewRecorder()
		h.login(badRec, badReq)
		if badRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on bad login %d, got %d", i+1, badRec.Code)
		}
	}

	// Succeed via JSON — must reset the bucket using decoded email (not r.FormValue).
	okBody, _ := json.Marshal(map[string]string{"email": "USER@EXAMPLE.COM", "password": "Str0ng!Pass#2026"})
	okReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(okBody))
	okReq.Header.Set("Content-Type", "application/json")
	okReq.RemoteAddr = "198.51.100.7:1234"
	okRec := httptest.NewRecorder()
	h.login(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on good login, got %d: %s", okRec.Code, okRec.Body.String())
	}

	// Next failure should be back at the base delay (50ms), not escalated (200ms).
	if got := tarpit.Failure("198.51.100.7:user@example.com"); got != 50*time.Millisecond {
		t.Fatalf("expected tarpit reset to base delay 50ms after JSON login, got %v", got)
	}
}
