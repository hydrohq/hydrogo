package auth_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func setupTestDB(t *testing.T) (*sql.DB, database.Dialect) {
	t.Helper()
	ctx := context.Background()
	dsn := filepath.Join(t.TempDir(), "mobile_test.sqlite")
	db, err := database.Open(ctx, database.SQLite, dsn)
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatalf("failed to apply migrations: %v", err)
	}

	// Insert test user
	nowStr := time.Now().UTC().Format(time.RFC3339)
	_, err = db.ExecContext(ctx, `INSERT INTO users (id, email, password_hash, role, active, created_at, updated_at)
		VALUES ('usr-123', 'mobile@example.com', 'hash', 'editor', 1, ?, ?)`, nowStr, nowStr)
	if err != nil {
		t.Fatalf("failed to insert user: %v", err)
	}

	return db, database.SQLite
}

func TestMobileAuthService_IssueAndRotate(t *testing.T) {
	db, dialect := setupTestDB(t)
	svc := auth.NewMobileAuthService(db, dialect)
	ctx := context.Background()

	// 1. Issue initial token pair
	tokens, err := svc.IssueTokenPair(ctx, "usr-123", "device-ios-1", "iPhone 16 Pro", "iOS")
	if err != nil {
		t.Fatalf("failed to issue tokens: %v", err)
	}
	if tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatalf("expected non-empty tokens, got: %+v", tokens)
	}

	// 2. Validate Access Token
	uid, devID, err := svc.ValidateAccessToken(ctx, tokens.AccessToken)
	if err != nil {
		t.Fatalf("failed to validate access token: %v", err)
	}
	if uid != "usr-123" || devID != "device-ios-1" {
		t.Fatalf("unexpected validated data: uid=%s, devID=%s", uid, devID)
	}

	// 3. Normal Refresh Token Rotation
	rotatedTokens, err := svc.RefreshTokenPair(ctx, tokens.RefreshToken)
	if err != nil {
		t.Fatalf("failed to rotate refresh token: %v", err)
	}
	if rotatedTokens.AccessToken == "" || rotatedTokens.RefreshToken == "" {
		t.Fatalf("expected non-empty rotated tokens: %+v", rotatedTokens)
	}

	// 4. Token Reuse Attack Detection: replaying the OLD refresh token after the
	// grace window must fail and revoke the whole family.
	stale := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	if _, err := db.ExecContext(ctx, `UPDATE mobile_device_sessions SET revoked_at = ? WHERE refresh_token_hash = ?`, stale, tokenHashForTest(tokens.RefreshToken)); err != nil {
		t.Fatalf("age rotated session: %v", err)
	}
	_, err = svc.RefreshTokenPair(ctx, tokens.RefreshToken)
	if err != auth.ErrTokenReused {
		t.Fatalf("expected ErrTokenReused, got: %v", err)
	}

	// 5. Subsequent attempts with the newer rotated token must now also fail because family was revoked!
	_, err = svc.RefreshTokenPair(ctx, rotatedTokens.RefreshToken)
	if err != auth.ErrInvalidToken && err != auth.ErrTokenReused {
		t.Fatalf("expected family revocation rejection, got: %v", err)
	}
}

func TestMobileAuthService_RefreshRetryWithinGraceWindowKeepsFamily(t *testing.T) {
	db, dialect := setupTestDB(t)
	svc := auth.NewMobileAuthService(db, dialect)
	ctx := context.Background()

	first, err := svc.IssueTokenPair(ctx, "usr-123", "device-retry", "iPhone", "iOS")
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := svc.RefreshTokenPair(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	// A client timeout retry arrives immediately with the just-rotated token.
	retried, err := svc.RefreshTokenPair(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("grace-window retry must succeed, got %v", err)
	}
	if retried.RefreshToken == first.RefreshToken || retried.RefreshToken == rotated.RefreshToken {
		t.Fatal("grace-window retry must issue a fresh refresh token")
	}
	if _, _, err := svc.ValidateAccessToken(ctx, rotated.AccessToken); !errors.Is(err, auth.ErrDeviceRevoked) {
		t.Fatalf("previous replacement token must be revoked after grace retry, got: %v", err)
	}
	if _, _, err := svc.ValidateAccessToken(ctx, retried.AccessToken); err != nil {
		t.Fatalf("retried access token invalid: %v", err)
	}
	// The family is still alive and can rotate again.
	if _, err := svc.RefreshTokenPair(ctx, retried.RefreshToken); err != nil {
		t.Fatalf("family was unexpectedly revoked: %v", err)
	}

	// A manually revoked device (no replaced_by marker) is never grace-retried.
	manual, err := svc.IssueTokenPair(ctx, "usr-123", "device-manual", "Pixel", "Android")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RevokeDevice(ctx, "usr-123", "device-manual"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshTokenPair(ctx, manual.RefreshToken); err != auth.ErrTokenReused {
		t.Fatalf("manually revoked token refresh = %v, want ErrTokenReused", err)
	}
}

func TestMobileAuthService_GraceRetryCannotBypassDeviceRevocation(t *testing.T) {
	db, dialect := setupTestDB(t)
	svc := auth.NewMobileAuthService(db, dialect)
	ctx := context.Background()

	first, err := svc.IssueTokenPair(ctx, "usr-123", "device-revoked-grace", "iPhone", "iOS")
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := svc.RefreshTokenPair(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if err := svc.RevokeDevice(ctx, "usr-123", "device-revoked-grace"); err != nil {
		t.Fatalf("revoke device: %v", err)
	}
	if _, err := svc.RefreshTokenPair(ctx, first.RefreshToken); !errors.Is(err, auth.ErrTokenReused) {
		t.Fatalf("grace retry after device revoke = %v, want ErrTokenReused", err)
	}
	if _, _, err := svc.ValidateAccessToken(ctx, rotated.AccessToken); !errors.Is(err, auth.ErrDeviceRevoked) {
		t.Fatalf("revoked device access token = %v, want ErrDeviceRevoked", err)
	}
	var live int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mobile_device_sessions WHERE device_id = ? AND revoked_at IS NULL`, "device-revoked-grace").Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 0 {
		t.Fatalf("grace retry left %d live sessions after device revocation, want 0", live)
	}
}

func TestMobileAuthService_RepeatedGraceRetryKeepsSingleLiveSession(t *testing.T) {
	db, dialect := setupTestDB(t)
	svc := auth.NewMobileAuthService(db, dialect)
	ctx := context.Background()

	first, err := svc.IssueTokenPair(ctx, "usr-123", "device-single-live", "iPhone", "iOS")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.RefreshTokenPair(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	third, err := svc.RefreshTokenPair(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("first grace retry: %v", err)
	}
	fourth, err := svc.RefreshTokenPair(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("second grace retry: %v", err)
	}
	for name, pair := range map[string]*auth.TokenPair{"second": second, "third": third} {
		if _, _, err := svc.ValidateAccessToken(ctx, pair.AccessToken); !errors.Is(err, auth.ErrDeviceRevoked) {
			t.Fatalf("%s session must be revoked, got %v", name, err)
		}
	}
	if _, _, err := svc.ValidateAccessToken(ctx, fourth.AccessToken); err != nil {
		t.Fatalf("latest session must be valid: %v", err)
	}
	var live int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mobile_device_sessions WHERE device_id = ? AND revoked_at IS NULL`, "device-single-live").Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 1 {
		t.Fatalf("live sessions after repeated grace retries = %d, want 1", live)
	}
}

func TestMobileAuthService_DeviceRevocation(t *testing.T) {
	db, dialect := setupTestDB(t)
	svc := auth.NewMobileAuthService(db, dialect)
	ctx := context.Background()

	tokens1, err := svc.IssueTokenPair(ctx, "usr-123", "device-iphone", "iPhone 15", "iOS")
	if err != nil {
		t.Fatalf("failed to issue token 1: %v", err)
	}
	tokens2, err := svc.IssueTokenPair(ctx, "usr-123", "device-android", "Pixel 9", "Android")
	if err != nil {
		t.Fatalf("failed to issue token 2: %v", err)
	}

	// Revoke device-iphone only
	if err := svc.RevokeDevice(ctx, "usr-123", "device-iphone"); err != nil {
		t.Fatalf("failed to revoke device: %v", err)
	}

	// iPhone token should now be rejected
	_, _, err = svc.ValidateAccessToken(ctx, tokens1.AccessToken)
	if err != auth.ErrDeviceRevoked {
		t.Fatalf("expected ErrDeviceRevoked, got: %v", err)
	}

	// Android token should still be valid
	uid, devID, err := svc.ValidateAccessToken(ctx, tokens2.AccessToken)
	if err != nil || devID != "device-android" {
		t.Fatalf("expected android device to remain valid, got uid=%s, devID=%s, err=%v", uid, devID, err)
	}

	// Revoke all devices
	if err := svc.RevokeAllDevices(ctx, "usr-123"); err != nil {
		t.Fatalf("failed to revoke all devices: %v", err)
	}

	// Android token should now also be rejected
	_, _, err = svc.ValidateAccessToken(ctx, tokens2.AccessToken)
	if err != auth.ErrDeviceRevoked {
		t.Fatalf("expected ErrDeviceRevoked after all-devices revocation, got: %v", err)
	}
}

func TestMobileAuthService_RejectsExpiredAccessToken(t *testing.T) {
	db, dialect := setupTestDB(t)
	svc := auth.NewMobileAuthService(db, dialect)
	ctx := context.Background()

	tokens, err := svc.IssueTokenPair(ctx, "usr-123", "device-expiring", "Test device", "iOS")
	if err != nil {
		t.Fatalf("issue token pair: %v", err)
	}
	_, err = db.ExecContext(ctx, `UPDATE mobile_device_sessions SET access_expires_at = ? WHERE access_token_hash = ?`, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339), tokenHashForTest(tokens.AccessToken))
	if err != nil {
		t.Fatalf("expire access token: %v", err)
	}
	if _, _, err := svc.ValidateAccessToken(ctx, tokens.AccessToken); err != auth.ErrInvalidToken {
		t.Fatalf("ValidateAccessToken error = %v, want ErrInvalidToken", err)
	}
}

func TestMobileAuthService_DisabledUserCannotRefresh(t *testing.T) {
	db, dialect := setupTestDB(t)
	svc := auth.NewMobileAuthService(db, dialect)
	ctx := context.Background()

	pair, err := svc.IssueTokenPair(ctx, "usr-123", "disabled-user-device", "Test device", "iOS")
	if err != nil {
		t.Fatalf("issue token pair: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE users SET active = ? WHERE id = ?`, 0, "usr-123"); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	if _, err := svc.RefreshTokenPair(ctx, pair.RefreshToken); !errors.Is(err, auth.ErrUserInactive) {
		t.Fatalf("RefreshTokenPair error = %v, want ErrUserInactive", err)
	}
	if _, _, err := svc.ValidateAccessToken(ctx, pair.AccessToken); !errors.Is(err, auth.ErrDeviceRevoked) {
		t.Fatalf("disabled user token validation = %v, want ErrDeviceRevoked", err)
	}
}

func tokenHashForTest(raw string) string {
	// The service deliberately stores only SHA-256 token digests.
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
}
