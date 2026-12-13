package security

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestAdminFenceCIDRAndGeoIP(t *testing.T) {
	t.Parallel()

	emptyFence, err := NewAdminFence(nil, nil, nil)
	if err != nil || emptyFence != nil {
		t.Fatalf("expected nil fence for empty rules, got %v, %v", emptyFence, err)
	}

	fence, err := NewAdminFence(
		[]string{"10.10.0.0/16", "2001:db8::1"},
		[]string{"TR"},
		func(_ *http.Request, ip netip.Addr) string {
			if ip.String() == "10.10.1.5" {
				return "TR"
			}
			if ip.String() == "10.10.2.5" {
				return "US"
			}
			return ""
		},
	)
	if err != nil {
		t.Fatalf("NewAdminFence failed: %v", err)
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := fence.Middleware(okHandler)

	// Allowed IP + Country on /admin
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.RemoteAddr = "10.10.1.5:54321"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for allowed IP+country, got %d", rec.Code)
	}

	// Allowed CIDR, wrong country on /api/v1/admin/users -> JSON 403
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	req.RemoteAddr = "10.10.2.5:1234"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"forbidden"`) {
		t.Fatalf("expected JSON 403 for disallowed country, got %d %q", rec.Code, rec.Body.String())
	}

	// Disallowed IP on /admin -> 403
	req = httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	req.RemoteAddr = "198.51.100.10:1234"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed IP, got %d", rec.Code)
	}

	// Invalid IP fails closed on admin paths
	req = httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.RemoteAddr = "not-an-ip"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unparseable IP, got %d", rec.Code)
	}

	// Public paths pass untouched regardless of CIDR/country
	req = httptest.NewRequest(http.MethodGet, "/api/v1/content/posts", nil)
	req.RemoteAddr = "198.51.100.10:1234"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for non-admin path, got %d", rec.Code)
	}
}
