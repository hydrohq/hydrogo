package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/modules/commerce"
)

func TestGoogleShoppingFeedEndpoint(t *testing.T) {
	h, _ := newTestHandler(t)

	// Unconfigured provider returns 404 cleanly.
	mux := http.NewServeMux()
	for _, rt := range h.Routes() {
		mux.Handle(rt.Pattern, rt.Handler)
	}
	rec404 := httptest.NewRecorder()
	mux.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/google-shopping.xml", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("unconfigured feed status = %d, want 404", rec404.Code)
	}

	h.MerchantFeed = func(context.Context) (commerce.MerchantFeed, error) {
		return commerce.MerchantFeed{
			Title: "Test Store",
			Link:  "https://shop.example.test",
			Items: []commerce.MerchantFeedItem{
				{
					ID:         "VAR-1",
					Title:      "Test Product",
					Link:       "https://shop.example.test/products/test-product",
					ImageLink:  "https://shop.example.test/media/img1",
					Available:  5,
					PriceCents: 25000,
					Currency:   "TRY",
					Brand:      "Test Store",
				},
			},
		}, nil
	}
	mux = http.NewServeMux()
	for _, rt := range h.Routes() {
		mux.Handle(rt.Pattern, rt.Handler)
	}

	for _, path := range []string{"/google-shopping.xml", "/api/v1/commerce/google-shopping.xml"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
			t.Fatalf("%s content-type = %q, want application/xml", path, ct)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<g:id>VAR-1</g:id>") || !strings.Contains(body, "<g:availability>in_stock</g:availability>") {
			t.Fatalf("%s unexpected XML body: %s", path, body)
		}
		if etag := rec.Header().Get("ETag"); etag == "" {
			t.Fatalf("%s missing ETag header", path)
		} else {
			req304 := httptest.NewRequest(http.MethodGet, path, nil)
			req304.Header.Set("If-None-Match", etag)
			rec304 := httptest.NewRecorder()
			mux.ServeHTTP(rec304, req304)
			if rec304.Code != http.StatusNotModified {
				t.Fatalf("%s conditional status = %d, want 304", path, rec304.Code)
			}
		}
	}

	for _, path := range []string{"/feeds/meta-catalog.xml", "/api/v1/commerce/feeds/meta-catalog.xml"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<g:availability>in stock</g:availability>") || !strings.Contains(body, "<g:inventory>5</g:inventory>") {
			t.Fatalf("%s unexpected Meta XML body: %s", path, body)
		}
		etag := rec.Header().Get("ETag")
		if etag == "" {
			t.Fatalf("%s missing ETag header", path)
		}
		req304 := httptest.NewRequest(http.MethodGet, path, nil)
		req304.Header.Set("If-None-Match", "W/"+etag)
		rec304 := httptest.NewRecorder()
		mux.ServeHTTP(rec304, req304)
		if rec304.Code != http.StatusNotModified {
			t.Fatalf("%s weak If-None-Match status = %d, want 304", path, rec304.Code)
		}
	}
}
