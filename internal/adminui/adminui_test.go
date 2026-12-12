package adminui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/router"
)

func TestAdminUIRoutes(t *testing.T) {
	routes := Routes()
	handler, err := router.New(routes, func(r *http.Request) bool { return true })
	if err != nil {
		t.Fatalf("router.New failed: %v", err)
	}

	t.Run("GET /admin serves index.html", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/admin", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Errorf("expected text/html, got %q", rec.Header().Get("Content-Type"))
		}
		if etag := rec.Header().Get("ETag"); etag == "" {
			t.Errorf("expected ETag header to be set")
		}
		if robots := rec.Header().Get("X-Robots-Tag"); !strings.Contains(robots, "noindex") || !strings.Contains(robots, "nofollow") {
			t.Errorf("expected X-Robots-Tag noindex,nofollow, got %q", robots)
		}
		if !strings.Contains(rec.Body.String(), "HydroGo Admin") {
			t.Errorf("expected body to contain HydroGo Admin, got %q", rec.Body.String())
		}
	})

	t.Run("GET /admin/login serves index.html fallback", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/admin/login", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Errorf("expected text/html, got %q", rec.Header().Get("Content-Type"))
		}
	})

	t.Run("ETag 304 response on If-None-Match", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/admin", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		etag := rec.Header().Get("ETag")
		req2 := httptest.NewRequest("GET", "/admin", nil)
		req2.Header.Set("If-None-Match", etag)
		rec2 := httptest.NewRecorder()
		handler.ServeHTTP(rec2, req2)

		if rec2.Code != http.StatusNotModified {
			t.Fatalf("expected 304, got %d", rec2.Code)
		}
	})

	t.Run("RoutesWithMeta injects tenant title, favicon and branding meta on F5", func(t *testing.T) {
		brandedRoutes := RoutesWithMeta(func(*http.Request) HeadMeta {
			return HeadMeta{
				Title:         "Acme Store Yönetim",
				BrandName:     "Acme Store",
				LogoURL:       "/brand/logo.svg",
				Color:         "#1F1B16",
				FaviconURL:    "/favicon.svg?v=2",
				DefaultLocale: "tr",
				ThemePreset:   "soft-app",
				ForceLight:    true,
				CustomCSSURL:  "/admin/custom.css?v=abcd1234",
			}
		})
		brandedHandler, err := router.New(brandedRoutes, func(r *http.Request) bool { return true })
		if err != nil {
			t.Fatalf("router.New failed: %v", err)
		}
		rec := httptest.NewRecorder()
		brandedHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/login", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, "HydroGo Admin") || strings.Contains(body, "/admin/favicon.svg") {
			t.Fatalf("default HydroGo title or favicon leaked into branded HTML:\n%s", body)
		}
		for _, want := range []string{
			`data-admin-theme="soft-app"`,
			`data-admin-force-light="true"`,
			`lang="tr"`,
			`<title>Acme Store Yönetim</title>`,
			`href="/favicon.svg?v=2"`,
			`<meta name="hydro-brand-name" content="Acme Store" />`,
			`<meta name="hydro-default-locale" content="tr" />`,
			`<meta name="hydro-theme-preset" content="soft-app" />`,
			`<meta name="hydro-theme-force-light" content="true" />`,
			`<link rel="stylesheet" data-hydro-custom-css="true" href="/admin/custom.css?v=abcd1234" />`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %s in rendered HTML:\n%s", want, body)
			}
		}
	})
}
