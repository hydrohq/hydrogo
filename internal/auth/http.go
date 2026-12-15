package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/hydrohq/hydrogo/internal/requestmeta"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/erasure"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/security"
)

// AuditRecorder records security-relevant authentication events.
type AuditRecorder interface {
	Record(ctx context.Context, action, targetID string) error
}

// DetailedAuditRecorder optionally records change details alongside an audit action.
type DetailedAuditRecorder interface {
	AuditRecorder
	RecordDetails(ctx context.Context, action, targetID string, before, after []byte) error
}

type AuditRecorderFunc func(context.Context, string, string) error

func (f AuditRecorderFunc) Record(ctx context.Context, action, targetID string) error {
	return f(ctx, action, targetID)
}

type RecoveryNotifier interface {
	SendPasswordReset(context.Context, string, string) error
}

type RecoveryNotifierFunc func(context.Context, string, string) error

func (f RecoveryNotifierFunc) SendPasswordReset(ctx context.Context, email, token string) error {
	return f(ctx, email, token)
}

type InviteNotifier interface {
	SendInvite(context.Context, string, string) error
}

type InviteNotifierFunc func(context.Context, string, string) error

func (f InviteNotifierFunc) SendInvite(ctx context.Context, email, token string) error {
	return f(ctx, email, token)
}

type HTTPRoute struct {
	Pattern string
	Public  bool
	Handler http.Handler
}

const maxAuthFormBytes = 16 << 10
const maxPermissionFormBytes = 256 << 10

// HTTPHandler exposes the small, session-backed authentication surface used by the server.
type HTTPHandler struct {
	Service                *AuthService
	Audit                  AuditRecorder
	Secure                 bool
	MFA                    *MFAService
	MFARequiredRoles       []Role
	MFADB                  database.Executor
	Transactions           database.Transactor
	LoginLimiter           security.RateLimiter
	MFALimiter             security.RateLimiter
	RecoveryLimiter        security.RateLimiter
	RecoveryConfirmLimiter security.RateLimiter
	InviteAcceptLimiter    security.RateLimiter
	LoginTarpit            *security.Tarpit
	Recovery               *PasswordRecovery
	RecoveryDB             database.Executor
	Notifier               RecoveryNotifier
	Invitation             *InvitationService
	InviteDB               database.Executor
	PublicOrigin           string
	InviteNotice           InviteNotifier
	SocialOAuth            *SocialOAuthHandler
	LoginSecurity          LoginSecurityTracker
	PasswordResetTTL       time.Duration
	InvitationTTL          time.Duration
	TokenLifetimeSettings  TokenLifetimeSettings
	ErasureLog             *erasure.Log
	EditionID              string
	// Logger is optional. When set, a failed audit write (e.g. the login_failed
	// or push.broadcast event below) is logged instead of silently discarded --
	// a brute-force attempt or an admin action that the audit trail never
	// recorded should not also go unnoticed by the operator.
	Logger *slog.Logger
}

func (h HTTPHandler) Routes() []HTTPRoute {
	routes := []HTTPRoute{
		{Pattern: "POST /auth/login", Public: true, Handler: http.HandlerFunc(h.login)},
		{Pattern: "POST /auth/logout", Handler: http.HandlerFunc(h.logout)},
		{Pattern: "GET /auth/me", Handler: http.HandlerFunc(h.me)},
		{Pattern: "GET /auth/me/export", Handler: http.HandlerFunc(h.exportUser)},
		{Pattern: "POST /auth/me/erasure", Handler: http.HandlerFunc(h.requestErasure)},
		{Pattern: "GET /auth/me/sessions", Handler: http.HandlerFunc(h.listSessions)},
		{Pattern: "POST /auth/me/sessions/revoke-others", Handler: http.HandlerFunc(h.revokeOtherSessions)},
		{Pattern: "POST /auth/me/session/extend", Handler: http.HandlerFunc(h.extendSession)},
		{Pattern: "POST /auth/me/credentials", Handler: http.HandlerFunc(h.changeCredentials)},
		{Pattern: "POST /auth/users/{id}/disable", Handler: http.HandlerFunc(h.disableUser)},
		{Pattern: "POST /auth/users/{id}/enable", Handler: http.HandlerFunc(h.enableUser)},
		{Pattern: "POST /auth/users/{id}/role", Handler: http.HandlerFunc(h.updateUserRole)},
		{Pattern: "POST /auth/users/{id}/permissions", Handler: http.HandlerFunc(h.updateUserPermissions)},
		{Pattern: "POST /auth/me/mfa/enroll", Handler: http.HandlerFunc(h.enrollMFA)},
		{Pattern: "POST /auth/me/mfa/enable", Handler: http.HandlerFunc(h.enableMFA)},
		{Pattern: "POST /auth/me/mfa/disable", Handler: http.HandlerFunc(h.disableMFA)},
		{Pattern: "POST /auth/password-reset/request", Public: true, Handler: http.HandlerFunc(h.requestPasswordReset)},
		{Pattern: "POST /auth/password-reset/confirm", Public: true, Handler: http.HandlerFunc(h.confirmPasswordReset)},
		{Pattern: "POST /auth/users/{id}/password-reset-link", Handler: http.HandlerFunc(h.adminPasswordResetLink)},
		{Pattern: "POST /admin/auth/invites", Handler: http.HandlerFunc(h.issueInvite)},
		{Pattern: "POST /api/v1/admin/users/invites", Handler: http.HandlerFunc(h.issueInvite)},
		{Pattern: "POST /api/v1/admin/users/{id}/disable", Handler: http.HandlerFunc(h.disableUser)},
		{Pattern: "POST /api/v1/admin/users/{id}/enable", Handler: http.HandlerFunc(h.enableUser)},
		{Pattern: "POST /api/v1/admin/users/{id}/role", Handler: http.HandlerFunc(h.updateUserRole)},
		{Pattern: "POST /api/v1/admin/users/{id}/permissions", Handler: http.HandlerFunc(h.updateUserPermissions)},
		{Pattern: "POST /api/v1/admin/users/{id}/password-reset-link", Handler: http.HandlerFunc(h.adminPasswordResetLink)},
		{Pattern: "POST /api/v1/admin/account/mfa/enroll", Handler: http.HandlerFunc(h.enrollMFA)},
		{Pattern: "POST /api/v1/admin/account/mfa/enable", Handler: http.HandlerFunc(h.enableMFA)},
		{Pattern: "POST /api/v1/admin/account/mfa/disable", Handler: http.HandlerFunc(h.disableMFA)},
		{Pattern: "GET /api/v1/admin/me", Public: true, Handler: http.HandlerFunc(h.adminMe)},
		{Pattern: "GET /api/v1/admin/account/tokens", Handler: http.HandlerFunc(h.listPersonalTokens)},
		{Pattern: "POST /api/v1/admin/account/tokens", Handler: http.HandlerFunc(h.issuePersonalToken)},
		{Pattern: "DELETE /api/v1/admin/account/tokens/{id}", Handler: http.HandlerFunc(h.revokePersonalToken)},
		{Pattern: "GET /api/v1/admin/account/devices", Handler: http.HandlerFunc(h.listAccountDevices)},
		{Pattern: "DELETE /api/v1/admin/account/devices/{deviceId}", Handler: http.HandlerFunc(h.revokeAccountDevice)},
		{Pattern: "POST /api/v1/admin/account/devices/revoke-all", Handler: http.HandlerFunc(h.revokeAllAccountDevices)},
		{Pattern: "GET /api/v1/admin/users/{id}/devices", Handler: http.HandlerFunc(h.listUserDevices)},
		{Pattern: "DELETE /api/v1/admin/users/{id}/devices/{deviceId}", Handler: http.HandlerFunc(h.revokeUserDevice)},
		{Pattern: "GET /api/v1/admin/api-keys", Handler: http.HandlerFunc(h.listAPIKeys)},
		{Pattern: "POST /api/v1/admin/api-keys", Handler: http.HandlerFunc(h.issueAPIKey)},
		{Pattern: "DELETE /api/v1/admin/api-keys/{id}", Handler: http.HandlerFunc(h.revokeAPIKey)},
		{Pattern: "POST /auth/invites/accept", Public: true, Handler: http.HandlerFunc(h.acceptInvite)},
	}
	if h.SocialOAuth != nil {
		social := *h.SocialOAuth
		social.Secure = h.Secure
		routes = append(routes, social.Routes()...)
	}
	return routes
}

func (h HTTPHandler) readTokenLifetimeSettings(ctx context.Context) (TokenLifetimes, bool, error) {
	if h.TokenLifetimeSettings == nil {
		return TokenLifetimes{}, false, nil
	}
	return h.TokenLifetimeSettings.Read(ctx)
}

func (h HTTPHandler) effectiveTokenLifetimes(ctx context.Context) (TokenLifetimes, error) {
	value := TokenLifetimes{PasswordReset: h.PasswordResetTTL, Invitation: h.InvitationTTL}
	if value.PasswordReset <= 0 {
		value.PasswordReset = time.Hour
	}
	if value.Invitation <= 0 {
		value.Invitation = 24 * time.Hour
	}
	configured, ok, err := h.readTokenLifetimeSettings(ctx)
	if err != nil {
		return TokenLifetimes{}, err
	}
	if ok {
		value = configured
	}
	return value, value.Validate()
}

func (h HTTPHandler) RouterRoutes() []router.Route {
	routes := h.Routes()
	result := make([]router.Route, 0, len(routes))
	for _, route := range routes {
		access := router.Protected
		if route.Public {
			access = router.Public
		}
		result = append(result, router.Route{Pattern: route.Pattern, Access: access, Handler: route.Handler})
	}
	return result
}

func noStoreAuthResponse(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (h HTTPHandler) recordAuthFailure(r *http.Request, email string) {
	digest := sha256.Sum256([]byte(NormalizeEmail(email)))
	target := hex.EncodeToString(digest[:])
	if detailed, ok := h.Audit.(DetailedAuditRecorder); ok {
		details, _ := json.Marshal(map[string]any{
			"ip":              clientIP(r),
			"user_agent":      r.UserAgent(),
			"method":          r.Method,
			"path":            r.URL.Path,
			"attempted_email": maskEmail(email),
			"status":          http.StatusUnauthorized,
			"reason":          "invalid_credentials",
		})
		if err := detailed.RecordDetails(r.Context(), "auth.login_failed", target, nil, details); err != nil && h.Logger != nil {
			h.Logger.ErrorContext(r.Context(), "audit write failed", "action", "auth.login_failed", "error", err)
		}
		return
	}
	h.recordAuthEvent(r, "auth.login_failed", target)
}

func maskEmail(email string) string {
	parts := strings.Split(email, "@")
	if len(parts) != 2 {
		if len(email) <= 3 {
			return "***"
		}
		return email[:2] + "***"
	}
	user, domain := parts[0], parts[1]
	if len(user) <= 2 {
		return user[:1] + "***@" + domain
	}
	return user[:2] + "***@" + domain
}

func (h HTTPHandler) recordAuthEvent(r *http.Request, action, target string) {
	if h.Audit == nil {
		return
	}
	if err := h.Audit.Record(r.Context(), action, target); err != nil && h.Logger != nil {
		h.Logger.ErrorContext(r.Context(), "audit write failed", "action", action, "error", err)
	}
}

func sessionToken(r *http.Request) string {
	cookie, _ := r.Cookie(SessionCookieName)
	if cookie == nil {
		return ""
	}
	return cookie.Value
}

func clientIP(r *http.Request) string { return requestmeta.ClientIP(r) }

func (h HTTPHandler) adminUser(r *http.Request) bool {
	user := UserFromContext(r.Context())
	return user != nil && user.Active && user.Role == RoleAdmin
}

func (h HTTPHandler) adminUserManage(r *http.Request) bool {
	user := UserFromContext(r.Context())
	return h.adminUser(r) && h.Service.Can(user, PermissionUsersManage)
}

func writeAuthDependencyError(w http.ResponseWriter, message string, err error, fallbackStatus int) {
	status := fallbackStatus
	if errors.Is(err, database.ErrDatabaseRequired) ||
		errors.Is(err, ErrUserRepositoryRequired) ||
		errors.Is(err, ErrSessionRepositoryRequired) ||
		errors.Is(err, ErrMFAStoreRequired) ||
		errors.Is(err, ErrRecoveryDependencyRequired) ||
		errors.Is(err, ErrInviteDependencyRequired) {
		status = http.StatusServiceUnavailable
	}
	http.Error(w, message, status)
}
