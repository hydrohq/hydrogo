package hydrogo

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
)

// RouteAccess classifies who may call a custom route registered via App.Route.
type RouteAccess uint8

const (
	// AccessPublic allows unauthenticated callers.
	AccessPublic RouteAccess = iota
	// AccessMember requires a valid member session cookie or mobile bearer token.
	AccessMember
	// AccessStaff requires an authenticated staff user (and optional permission).
	AccessStaff
)

// RoutePolicy configures authentication and authorization for a custom route.
type RoutePolicy struct {
	Access     RouteAccess
	Permission string
}

// PublicAccess marks a custom route as publicly accessible.
func PublicAccess() RoutePolicy {
	return RoutePolicy{Access: AccessPublic}
}

// RequireMember requires a signed-in member (session cookie or bearer token).
func RequireMember() RoutePolicy {
	return RoutePolicy{Access: AccessMember}
}

// RequireStaff requires an active staff user, optionally holding permission.
func RequireStaff(permission string) RoutePolicy {
	return RoutePolicy{Access: AccessStaff, Permission: strings.TrimSpace(permission)}
}

// RouteOption configures optional behavior on a custom route.
type RouteOption func(*RouteSpec)

// CSRFExempt exempts a custom route from browser CSRF checks (useful for
// third-party signed webhook receivers that do their own HMAC verification).
func CSRFExempt() RouteOption {
	return func(spec *RouteSpec) {
		spec.CSRFExempt = true
	}
}

// RouteSpec describes a custom HTTP endpoint registered on an App.
type RouteSpec struct {
	Pattern    string
	Access     RouteAccess
	Permission string
	CSRFExempt bool
	Handler    http.Handler
}

// Route registers a custom HTTP endpoint on a. Pattern uses Go ServeMux syntax
// such as "POST /api/v1/custom/quote".
func (a *App) Route(pattern string, policy RoutePolicy, handler http.HandlerFunc, opts ...RouteOption) error {
	if a == nil {
		return errors.New("app is required")
	}
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" || handler == nil {
		return errors.New("route pattern and handler are required")
	}
	spec := RouteSpec{
		Pattern:    trimmed,
		Access:     policy.Access,
		Permission: strings.TrimSpace(policy.Permission),
		Handler:    handler,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&spec)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.routePatterns == nil {
		a.routePatterns = make(map[string]struct{})
	}
	if _, exists := a.routePatterns[trimmed]; exists {
		return errors.New("duplicate custom route pattern: " + trimmed)
	}
	a.routePatterns[trimmed] = struct{}{}
	a.routes = append(a.routes, spec)
	return nil
}

// Routes returns a snapshot copy of registered custom routes.
func (a *App) Routes() []RouteSpec {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]RouteSpec(nil), a.routes...)
}

// MemberPrincipal identifies the authenticated member on a RequireMember route.
type MemberPrincipal struct {
	ID    string
	Email string
}

// StaffPrincipal identifies the authenticated staff user on a RequireStaff route.
type StaffPrincipal struct {
	ID    string
	Email string
	Role  string
}

type memberContextKey struct{}
type staffContextKey struct{}
type tenantIDContextKey struct{}

// WithMemberContext attaches a MemberPrincipal to ctx.
func WithMemberContext(ctx context.Context, member MemberPrincipal) context.Context {
	return context.WithValue(ctx, memberContextKey{}, member)
}

// MemberFromContext returns the authenticated MemberPrincipal if present.
func MemberFromContext(ctx context.Context) (MemberPrincipal, bool) {
	if ctx == nil {
		return MemberPrincipal{}, false
	}
	member, ok := ctx.Value(memberContextKey{}).(MemberPrincipal)
	return member, ok
}

// WithStaffContext attaches a StaffPrincipal to ctx.
func WithStaffContext(ctx context.Context, staff StaffPrincipal) context.Context {
	return context.WithValue(ctx, staffContextKey{}, staff)
}

// StaffFromContext returns the authenticated StaffPrincipal if present.
func StaffFromContext(ctx context.Context) (StaffPrincipal, bool) {
	if ctx == nil {
		return StaffPrincipal{}, false
	}
	staff, ok := ctx.Value(staffContextKey{}).(StaffPrincipal)
	return staff, ok
}

// WithTenantIDContext attaches the resolved tenant ID to ctx.
func WithTenantIDContext(ctx context.Context, tenantID string) context.Context {
	return context.WithValue(ctx, tenantIDContextKey{}, tenantID)
}

// TenantIDFromContext returns the resolved tenant ID attached to ctx, if any.
func TenantIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	tenantID, _ := ctx.Value(tenantIDContextKey{}).(string)
	return tenantID
}

// WriteData writes a standard HydroGo JSON envelope {"data": ..., "metadata": ...}.
func WriteData(w http.ResponseWriter, status int, data any, metadata any) {
	api.WriteData(w, status, data, metadata)
}

// WriteError writes a structured HydroGo error envelope carrying request_id.
func WriteError(w http.ResponseWriter, r *http.Request, status int, message string, fields map[string]string) {
	api.WriteError(w, r, status, message, fields)
}

// DecodeJSON reads a bounded JSON request body into dst, writing a 400 or 413
// error envelope on failure and returning false.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	return api.DecodeJSON(w, r, dst, maxBytes)
}
