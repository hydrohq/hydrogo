package security

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSandboxGuardMiddleware(t *testing.T) {
	t.Parallel()

	if guard := NewSandboxGuard(false, true); guard != nil {
		t.Fatalf("expected nil SandboxGuard when disabled, got %+v", guard)
	}

	guard := NewSandboxGuard(true, true)
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := guard.Middleware(okHandler)

	blockedCases := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/admin/system"},
		{http.MethodPost, "/api/v1/admin/system/upgrade"},
		{http.MethodPost, "/api/v1/admin/backups"},
		{http.MethodPost, "/api/v1/admin/security/ip-bans"},
		{http.MethodDelete, "/api/v1/admin/security/ip-bans"},
		{http.MethodPut, "/api/v1/admin/auth/oauth"},
		{http.MethodPost, "/api/v1/admin/account/password"},
		{http.MethodDelete, "/api/v1/admin/users/u-1"},
		{http.MethodDelete, "/api/v1/admin/roles/r-1"},
	}
	for _, tc := range blockedCases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s: expected 403, got %d", tc.method, tc.path, rec.Code)
		}
		if rec.Header().Get("X-Hydro-Sandbox") != "active" {
			t.Fatalf("%s %s: expected X-Hydro-Sandbox header", tc.method, tc.path)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !strings.Contains(body["error"], "sandbox") {
			t.Fatalf("%s %s: expected sandbox JSON error, got %q", tc.method, tc.path, rec.Body.String())
		}
	}

	allowedCases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/admin"},
		{http.MethodGet, "/api/v1/admin/system"},
		{http.MethodPost, "/api/v1/admin/content/projects"},
		{http.MethodPatch, "/api/v1/admin/content/projects/123"},
		{http.MethodPost, "/api/v1/admin/workflows/run"},
	}
	for _, tc := range allowedCases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: expected 200, got %d", tc.method, tc.path, rec.Code)
		}
		if rec.Header().Get("X-Hydro-Sandbox") != "active" {
			t.Fatalf("%s %s: expected X-Hydro-Sandbox header", tc.method, tc.path)
		}
	}
}
