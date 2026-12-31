package adminui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminUIStorefrontAndMetaHelpersMax(t *testing.T) {
	if html, err := StorefrontHTML(); err == nil && len(html) == 0 {
		t.Fatal("unexpected empty storefront HTML")
	}
	if tags := StorefrontAssetTags(); tags != "" && !strings.Contains(tags, "<script") && !strings.Contains(tags, "<link") {
		t.Fatalf("unexpected asset tags: %q", tags)
	}

	cases := map[string]string{
		"/f.svg?v=1":  `type="image/svg+xml"`,
		"/f.png#hash": `type="image/png"`,
		"/f.ico":      `type="image/x-icon"`,
		"/f.webp":     `type="image/webp"`,
		"/f.bin":      `<link rel="icon" href="/f.bin" />`,
	}
	for href, want := range cases {
		if got := buildFaviconLinkTag(href); !strings.Contains(got, want) {
			t.Fatalf("buildFaviconLinkTag(%q) = %q, want substring %q", href, got, want)
		}
	}

	if got := sanitizeSimpleToken("  tr-TR "); got != "tr-TR" {
		t.Fatalf("sanitizeSimpleToken valid = %q", got)
	}
	for _, bad := range []string{"", "this-token-is-way-too-long-123", "en\" onclick=alert(1)"} {
		if got := sanitizeSimpleToken(bad); got != "" {
			t.Fatalf("sanitizeSimpleToken(%q) = %q, want empty", bad, got)
		}
	}

	routes := RoutesWithMeta(func(*http.Request) HeadMeta {
		return HeadMeta{
			Title:         "Custom Admin",
			BrandName:     "Acme",
			FaviconURL:    "/brand.webp",
			DefaultLocale: "tr",
			ThemePreset:   "slate",
			ForceLight:    true,
			Color:         "#112233",
		}
	})
	if len(routes) == 0 {
		t.Fatal("expected routes")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	routes[0].Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/ status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Custom Admin") || !strings.Contains(body, "image/webp") {
		t.Fatalf("expected injected metadata in admin HTML")
	}

	etag := rec.Header().Get("ETag")
	if etag != "" {
		rec304 := httptest.NewRecorder()
		req304 := httptest.NewRequest(http.MethodGet, "/admin/", nil)
		req304.Header.Set("If-None-Match", etag)
		routes[0].Handler.ServeHTTP(rec304, req304)
		if rec304.Code != http.StatusNotModified {
			t.Fatalf("expected 304 on ETag match, got %d", rec304.Code)
		}
	}
}
