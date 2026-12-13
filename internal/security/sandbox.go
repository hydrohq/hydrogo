package security

import (
	"encoding/json"
	"net/http"
	"strings"
)

// SandboxGuard protects public evaluation sandboxes from destructive mutations
// (upgrades, IP bans, backup triggers, user/role deletion, password changes) while
// leaving content/workflow/UI exploration intact.
type SandboxGuard struct {
	Enabled          bool
	BlockDestructive bool
}

// NewSandboxGuard returns a SandboxGuard when enabled is true, or nil otherwise.
func NewSandboxGuard(enabled, blockDestructive bool) *SandboxGuard {
	if !enabled {
		return nil
	}
	return &SandboxGuard{
		Enabled:          true,
		BlockDestructive: blockDestructive,
	}
}

// Middleware stamps X-Hydro-Sandbox on admin surfaces and refuses destructive host operations.
func (g *SandboxGuard) Middleware(next http.Handler) http.Handler {
	if g == nil || !g.Enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if IsAdminFencePath(path) {
			w.Header().Set("X-Hydro-Sandbox", "active")
			if g.BlockDestructive && isSandboxBlockedMutation(r.Method, path) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "disabled in public sandbox mode"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isSandboxBlockedMutation(method, path string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return false
	}
	blockedPrefixes := []string{
		"/api/v1/admin/system",
		"/api/v1/admin/backups",
		"/api/v1/admin/security/ip-bans",
		"/api/v1/admin/auth/oauth",
		"/api/v1/admin/account/password",
	}
	for _, prefix := range blockedPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	if method == http.MethodDelete {
		if strings.HasPrefix(path, "/api/v1/admin/users/") || strings.HasPrefix(path, "/api/v1/admin/roles/") {
			return true
		}
	}
	return false
}
