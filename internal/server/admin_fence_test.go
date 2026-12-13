package server

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/hydrohq/hydrogo/internal/requestmeta"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/security"
)

func TestServerAdminFenceAndProvenanceIntegration(t *testing.T) {
	t.Parallel()

	ext, err := requestmeta.NewIPExtractor(true, []string{"127.0.0.0/8"}, false)
	if err != nil {
		t.Fatal(err)
	}
	fence, err := security.NewAdminFence(
		[]string{"203.0.113.0/24"},
		[]string{"TR"},
		func(_ *http.Request, ip netip.Addr) string {
			if ip.String() == "203.0.113.42" {
				return "TR"
			}
			return "DE"
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	var gotProv requestmeta.Provenance
	handler := NewHandler(Config{
		ClientIP:   ext,
		AdminFence: fence,
		NodeID:     "edge-1",
		Region:     "eu-central",
		CountryLookup: func(r *http.Request) string {
			if requestmeta.ClientIP(r) == "203.0.113.42" {
				return "TR"
			}
			return "DE"
		},
		Routes: []router.Route{
			{
				Pattern: "GET /admin/panel",
				Access:  router.Public,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					gotProv, _ = requestmeta.ProvenanceFromContext(r.Context())
					w.WriteHeader(http.StatusOK)
				}),
			},
			{
				Pattern: "GET /api/v1/public/ping",
				Access:  router.Public,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				}),
			},
		},
	})

	// Denied IP on /admin/panel
	req := httptest.NewRequest(http.MethodGet, "http://localhost/admin/panel", nil)
	req.RemoteAddr = "127.0.0.1:4000"
	req.Header.Set("X-Forwarded-For", "198.51.100.20")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for outside CIDR, got %d", rec.Code)
	}

	// Allowed CIDR + Country on /admin/panel stamps provenance
	req = httptest.NewRequest(http.MethodGet, "http://localhost/admin/panel", nil)
	req.RemoteAddr = "127.0.0.1:4000"
	req.Header.Set("X-Forwarded-For", "203.0.113.42")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for allowed admin request, got %d", rec.Code)
	}
	if gotProv.IP != "203.0.113.42" || gotProv.Country != "TR" || gotProv.Node != "edge-1" || gotProv.Region != "eu-central" {
		t.Fatalf("unexpected provenance from handler: %+v", gotProv)
	}

	// Public route bypasses AdminFence
	req = httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/public/ping", nil)
	req.RemoteAddr = "127.0.0.1:4000"
	req.Header.Set("X-Forwarded-For", "198.51.100.20")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for public route, got %d", rec.Code)
	}
}
