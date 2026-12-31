package transport

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSiteTransportValidatorsAndSitemapMax(t *testing.T) {
	if !validOptionalPhone("") || !validOptionalPhone("+90 555 123 4567") {
		t.Fatal("expected valid optional phones")
	}
	if !validInternalOrHTTPSURL("/assets/logo.png") || !validInternalOrHTTPSURL("https://example.com/a.png") {
		t.Fatal("expected valid internal/https URLs")
	}
	if !validPercentOption("") || !validPercentOption("50") || validPercentOption("120") || validPercentOption("0") {
		t.Fatal("unexpected validPercentOption behavior")
	}
	inRange := validIntRange(1, 10)
	if !inRange("") || !inRange("5") || inRange("11") || inRange("abc") {
		t.Fatal("unexpected validIntRange behavior")
	}
	if !validOptionalDate("") || !validOptionalDate("2026-05-01") || validOptionalDate("05/01/2026") {
		t.Fatal("unexpected validOptionalDate behavior")
	}
	if !ValidBrandColor("") || !ValidBrandColor("#1a2B3c") || ValidBrandColor("red") || ValidBrandColor("#12345z") {
		t.Fatal("unexpected ValidBrandColor behavior")
	}
	chk := maxLen(5)
	if !chk("abc") || chk("abcdef") || chk("a\x00b") {
		t.Fatal("unexpected maxLen behavior")
	}

	// sitemapPart rejects invalid/non-positive part numbers.
	rec := httptest.NewRecorder()
	(Handler{}).sitemapPart(rec, httptest.NewRequest(http.MethodGet, "/sitemap-pages.xml?part=0", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for part=0, got %d", rec.Code)
	}
}
