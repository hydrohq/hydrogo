package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminMeProbeReturnsNullInsteadOfUnauthorized(t *testing.T) {
	h := HTTPHandler{}
	probe := httptest.NewRequest(http.MethodGet, "/api/v1/admin/me", nil)
	probe.Header.Set("X-Hydro-Auth-Probe", "1")
	rec := httptest.NewRecorder()
	h.adminMe(rec, probe)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"data":null`) {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	normal := httptest.NewRequest(http.MethodGet, "/api/v1/admin/me", nil)
	rec = httptest.NewRecorder()
	h.adminMe(rec, normal)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("plain anonymous /me must stay 401, got %d", rec.Code)
	}
}
