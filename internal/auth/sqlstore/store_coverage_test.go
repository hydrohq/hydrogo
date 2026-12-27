package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

func openMigratedAuthDB(t *testing.T) (*UserStore, *SessionStore, func()) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "auth.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return NewUserStore(db, database.SQLite), NewSessionStore(db, database.SQLite), func() {
		_ = db.Close()
	}
}

func TestUserStoreLifecyclePermissionsRecoveryAndMFA(t *testing.T) {
	ctx := context.Background()
	users, sessions, closeDB := openMigratedAuthDB(t)
	defer closeDB()

	tx, err := users.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := &auth.User{
		ID:           "u-cov-1",
		Email:        "Alice@Example.Test",
		PasswordHash: "hash-v1",
		Role:         auth.RoleEditor,
		Active:       true,
	}
	if err := users.CreateUserTx(ctx, tx, u); err != nil {
		_ = tx.Rollback()
		t.Fatalf("CreateUserTx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	got, err := users.GetByID(ctx, "u-cov-1")
	if err != nil || got.Email != "alice@example.test" || !got.Active {
		t.Fatalf("GetByID got=%+v err=%v", got, err)
	}
	if _, err := users.GetByID(ctx, "missing"); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("GetByID missing err=%v", err)
	}

	count, err := users.Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("Count=%d err=%v", count, err)
	}

	// Admin listing + permission overrides round-trip + clear
	overrides := map[string]bool{
		auth.PermissionMembersManage: true,
		auth.PermissionUsersManage:   false,
	}
	if err := users.ReplacePermissionOverrides(ctx, u.ID, overrides); err != nil {
		t.Fatalf("ReplacePermissionOverrides: %v", err)
	}
	loaded, err := users.LoadPermissionOverrides(ctx, u.ID)
	if err != nil || !loaded[auth.PermissionMembersManage] || loaded[auth.PermissionUsersManage] {
		t.Fatalf("LoadPermissionOverrides=%+v err=%v", loaded, err)
	}
	list, err := users.List(ctx)
	if err != nil || len(list) != 1 || !list[0].PermissionOverrides[auth.PermissionMembersManage] {
		t.Fatalf("List=%+v err=%v", list, err)
	}
	if err := users.ReplacePermissionOverrides(ctx, u.ID, nil); err != nil {
		t.Fatalf("clear overrides: %v", err)
	}
	loaded, err = users.LoadPermissionOverrides(ctx, u.ID)
	if err != nil || len(loaded) != 0 {
		t.Fatalf("expected cleared overrides, got %+v err=%v", loaded, err)
	}

	// Role update & invalid role / missing user
	if err := users.UpdateRole(ctx, u.ID, auth.RoleAdmin); err != nil {
		t.Fatalf("UpdateRole: %v", err)
	}
	if err := users.UpdateRole(ctx, u.ID, auth.Role("INVALID!")); err == nil {
		t.Fatal("expected error for invalid role")
	}
	if err := users.UpdateRole(ctx, "missing", auth.RoleViewer); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}

	// SetActive & LoginSecuritySummary
	if err := users.SetActive(ctx, u.ID, false); err != nil {
		t.Fatalf("SetActive false: %v", err)
	}
	if err := users.SetActive(ctx, "missing", true); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("SetActive missing err=%v", err)
	}
	if err := users.SetActive(ctx, u.ID, true); err != nil {
		t.Fatalf("SetActive true: %v", err)
	}
	loginAt := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	if _, err := users.RecordSuccessfulLogin(ctx, u.ID, "198.51.100.7", loginAt); err != nil {
		t.Fatalf("RecordSuccessfulLogin: %v", err)
	}
	summary, err := users.LoginSecuritySummary(ctx, u.ID)
	if err != nil || summary.FailedAttempts != 0 {
		t.Fatalf("LoginSecuritySummary=%+v err=%v", summary, err)
	}

	// MFA factor + single-use recovery code consumption (replay rejected)
	txMFA, err := users.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := users.PutFactor(ctx, txMFA, u.ID, []byte("cipher-bytes"), true); err != nil {
		_ = txMFA.Rollback()
		t.Fatalf("PutFactor: %v", err)
	}
	if err := users.PutRecoveryCode(ctx, txMFA, u.ID, "rc-1", "code-hash-1"); err != nil {
		_ = txMFA.Rollback()
		t.Fatalf("PutRecoveryCode: %v", err)
	}
	if err := users.ConsumeRecoveryCode(ctx, txMFA, u.ID, "code-hash-1", time.Now().UTC()); err != nil {
		_ = txMFA.Rollback()
		t.Fatalf("first ConsumeRecoveryCode: %v", err)
	}
	if err := users.ConsumeRecoveryCode(ctx, txMFA, u.ID, "code-hash-1", time.Now().UTC()); !errors.Is(err, auth.ErrMFAInvalidCode) {
		_ = txMFA.Rollback()
		t.Fatalf("replay ConsumeRecoveryCode expected ErrMFAInvalidCode, got %v", err)
	}
	if err := txMFA.Commit(); err != nil {
		t.Fatal(err)
	}

	// Recovery store: password update, email update, email verification owner + lock + verify
	txRec, err := users.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := users.UpdatePassword(ctx, txRec, u.ID, "hash-v2"); err != nil {
		_ = txRec.Rollback()
		t.Fatalf("UpdatePassword: %v", err)
	}
	if err := users.UpdatePassword(ctx, txRec, "missing", "hash-v2"); !errors.Is(err, auth.ErrUserNotFound) {
		_ = txRec.Rollback()
		t.Fatalf("UpdatePassword missing expected ErrUserNotFound, got %v", err)
	}
	now := time.Now().UTC()
	if err := users.CreateRecoveryToken(ctx, txRec, "rt-1", u.ID, auth.EmailVerificationPurpose, "tok-hash-1", now.Add(time.Hour), now); err != nil {
		_ = txRec.Rollback()
		t.Fatalf("CreateRecoveryToken: %v", err)
	}
	ownerID, err := users.FindEmailVerificationOwnerTx(ctx, txRec, "tok-hash-1", now)
	if err != nil || ownerID != u.ID {
		_ = txRec.Rollback()
		t.Fatalf("FindEmailVerificationOwnerTx=%q err=%v", ownerID, err)
	}
	if _, err := users.FindEmailVerificationOwnerTx(ctx, txRec, "missing", now); !errors.Is(err, auth.ErrEmailVerificationInvalid) {
		_ = txRec.Rollback()
		t.Fatalf("FindEmailVerificationOwnerTx missing err=%v", err)
	}
	if _, _, err := users.LockEmailVerificationUserTx(ctx, txRec, u.ID); err != nil {
		_ = txRec.Rollback()
		t.Fatalf("LockEmailVerificationUserTx: %v", err)
	}
	if err := users.SetEmailVerifiedTx(ctx, txRec, u.ID, now); err != nil {
		_ = txRec.Rollback()
		t.Fatalf("SetEmailVerifiedTx: %v", err)
	}
	// UpdateEmail clears email_verified_at and deletes pending email verification tokens
	if err := users.UpdateEmail(ctx, txRec, u.ID, "alice.new@example.test"); err != nil {
		_ = txRec.Rollback()
		t.Fatalf("UpdateEmail: %v", err)
	}
	if _, err := users.FindEmailVerificationOwnerTx(ctx, txRec, "tok-hash-1", now); !errors.Is(err, auth.ErrEmailVerificationInvalid) {
		_ = txRec.Rollback()
		t.Fatalf("expected verification token cleared after UpdateEmail, got %v", err)
	}
	if err := txRec.Commit(); err != nil {
		t.Fatal(err)
	}

	// SessionStore lifecycle: Create, Get, Touch, DeleteByTokenHash, DeleteExpired, DeleteByUserID, DeleteByUserIDTx
	for _, spec := range []struct {
		id      string
		hash    string
		expires time.Time
	}{
		{"s-active", "h-active", now.Add(time.Hour)},
		{"s-other", "h-other", now.Add(time.Hour)},
		{"s-exp", "h-exp", now.Add(-time.Hour)},
	} {
		if err := sessions.Create(ctx, &auth.Session{
			ID:         spec.id,
			UserID:     u.ID,
			TokenHash:  spec.hash,
			ExpiresAt:  spec.expires,
			CreatedAt:  now,
			LastSeenAt: now.Add(-30 * time.Minute),
			UserAgent:  "test-agent",
			IPAddress:  "127.0.0.1",
		}); err != nil {
			t.Fatalf("Create session %s: %v", spec.id, err)
		}
	}

	newSeen := now.Add(5 * time.Minute)
	if err := sessions.Touch(ctx, "h-active", newSeen); err != nil {
		t.Fatalf("Touch: %v", err)
	}
	sess, err := sessions.GetByTokenHash(ctx, "h-active")
	if err != nil || sess.ID != "s-active" {
		t.Fatalf("GetByTokenHash=%+v err=%v", sess, err)
	}
	deleted, err := sessions.DeleteExpired(ctx, now)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteExpired=%d err=%v", deleted, err)
	}
	if err := sessions.DeleteByTokenHash(ctx, "h-active"); err != nil {
		t.Fatalf("DeleteByTokenHash: %v", err)
	}
	if _, err := sessions.GetByTokenHash(ctx, "h-active"); err == nil {
		t.Fatal("expected deleted session not found")
	}
	txDel, err := users.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.DeleteByUserIDTx(ctx, txDel, u.ID); err != nil {
		_ = txDel.Rollback()
		t.Fatalf("DeleteByUserIDTx: %v", err)
	}
	if err := txDel.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := sessions.Create(ctx, &auth.Session{
		ID:         "s-final",
		UserID:     u.ID,
		TokenHash:  "h-final",
		ExpiresAt:  now.Add(time.Hour),
		CreatedAt:  now,
		LastSeenAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := sessions.DeleteByUserID(ctx, u.ID); err != nil {
		t.Fatalf("DeleteByUserID: %v", err)
	}
	active, err := sessions.ListByUserID(ctx, u.ID, now)
	if err != nil || len(active) != 0 {
		t.Fatalf("expected 0 sessions after DeleteByUserID, got %+v err=%v", active, err)
	}
}

func TestOAuthIdentityStoreLinkResolveAndTenantGuards(t *testing.T) {
	ctx := context.Background()
	users, _, closeDB := openMigratedAuthDB(t)
	defer closeDB()

	if err := users.Create(ctx, &auth.User{
		ID:           "u-oauth-1",
		Email:        "sso@example.test",
		PasswordHash: "hash",
		Role:         auth.RoleAdmin,
		Active:       true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := users.Create(ctx, &auth.User{
		ID:           "u-oauth-inactive",
		Email:        "inactive@example.test",
		PasswordHash: "hash",
		Role:         auth.RoleViewer,
		Active:       false,
	}); err != nil {
		t.Fatal(err)
	}

	oauthStore := OAuthIdentityStore{DB: users.db, Dialect: database.SQLite, RequireTenantScope: false}

	// Unverified email rejected
	if _, err := oauthStore.ResolveOAuth(ctx, auth.OAuthIdentity{
		Provider: "google", Subject: "sub-1", Email: "sso@example.test", EmailVerified: false,
	}); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("unverified oauth expected ErrInvalidCredentials, got %v", err)
	}
	// Unknown user rejected
	if _, err := oauthStore.ResolveOAuth(ctx, auth.OAuthIdentity{
		Provider: "google", Subject: "sub-unknown", Email: "nobody@example.test", EmailVerified: true,
	}); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("unknown oauth expected ErrUserNotFound, got %v", err)
	}
	// Inactive user rejected
	if _, err := oauthStore.ResolveOAuth(ctx, auth.OAuthIdentity{
		Provider: "google", Subject: "sub-inact", Email: "inactive@example.test", EmailVerified: true,
	}); !errors.Is(err, auth.ErrUserInactive) {
		t.Fatalf("inactive oauth expected ErrUserInactive, got %v", err)
	}

	// First resolve links identity and marks email verified
	linked, err := oauthStore.ResolveOAuth(ctx, auth.OAuthIdentity{
		Provider: "google", Subject: "sub-1", Email: "SSO@Example.Test", EmailVerified: true,
	})
	if err != nil || linked.ID != "u-oauth-1" || linked.EmailVerifiedAt == nil {
		t.Fatalf("first ResolveOAuth got=%+v err=%v", linked, err)
	}
	// Second resolve hits already-linked JOIN path
	resolved, err := oauthStore.ResolveOAuth(ctx, auth.OAuthIdentity{
		Provider: "google", Subject: "sub-1", Email: "sso@example.test", EmailVerified: true,
	})
	if err != nil || resolved.ID != "u-oauth-1" {
		t.Fatalf("second ResolveOAuth got=%+v err=%v", resolved, err)
	}

	// Tenant-scoped store requires scope in context
	scoped := OAuthIdentityStore{DB: users.db, Dialect: database.SQLite, RequireTenantScope: true}
	if _, err := scoped.ResolveOAuth(ctx, auth.OAuthIdentity{
		Provider: "google", Subject: "sub-1", Email: "sso@example.test", EmailVerified: true,
	}); err == nil {
		t.Fatal("expected tenant scope error without scope in context")
	}
	_ = tenant.Scope{}
}
