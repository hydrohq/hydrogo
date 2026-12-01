package security

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHeadersMiddlewareSetsSecurityContract(t *testing.T) {
	handler := HeadersMiddleware(HeaderConfig{EnableHSTS: true})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusNoContent {
		t.Errorf("status = %d", response.Code)
	}
	if response.Header().Get("Strict-Transport-Security") == "" {
		t.Error("HSTS header missing")
	}
}

func TestInlineCSPDirectivesHashEachExactBlock(t *testing.T) {
	script, style := []byte("window.ready=true;"), []byte("body{display:grid}")
	scriptHash, styleHash := sha256.Sum256(script), sha256.Sum256(style)
	document := []byte("<script>" + string(script) + "</script><style>" + string(style) + "</style>")
	got := InlineCSPDirectives(document)
	for _, want := range []string{
		"script-src 'sha256-" + base64.StdEncoding.EncodeToString(scriptHash[:]) + "'",
		"style-src 'sha256-" + base64.StdEncoding.EncodeToString(styleHash[:]) + "'",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("inline CSP directives missing %q: %s", want, got)
		}
	}
}

func TestInlineCSPHashesReturnsUnquotedExactDigests(t *testing.T) {
	script := []byte("window.ready=true;")
	want := sha256.Sum256(script)
	scripts, styles := InlineCSPHashes([]byte("<script>" + string(script) + "</script>"))
	if len(scripts) != 1 || scripts[0] != base64.StdEncoding.EncodeToString(want[:]) {
		t.Fatalf("script hashes = %v", scripts)
	}
	if len(styles) != 0 {
		t.Fatalf("style hashes = %v", styles)
	}
}

func TestHeadersMiddlewareAllowsConfiguredInlineHashes(t *testing.T) {
	handler := HeadersMiddleware(HeaderConfig{ScriptHashes: []string{"script-hash"}, StyleHashes: []string{"style-hash"}})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	csp := response.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self' 'sha256-script-hash'", "style-src 'self' 'sha256-style-hash'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP missing %q: %s", want, csp)
		}
	}
}

func TestAllowSameOriginFrameReplacesStrictFramePolicy(t *testing.T) {
	response := httptest.NewRecorder()
	handler := HeadersMiddleware(HeaderConfig{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		AllowSameOriginFrame(w.Header())
		w.WriteHeader(http.StatusOK)
	}))
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/preview", nil))
	csp := response.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("same-origin frame policy = %q", csp)
	}
	if got := response.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("X-Frame-Options = %q", got)
	}
}

func TestHeadersMiddlewareAllowCloudflareInsights(t *testing.T) {
	defaultHandler := HeadersMiddleware(HeaderConfig{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defaultRes := httptest.NewRecorder()
	defaultHandler.ServeHTTP(defaultRes, httptest.NewRequest(http.MethodGet, "/", nil))
	defaultCSP := defaultRes.Header().Get("Content-Security-Policy")
	if strings.Contains(defaultCSP, "cloudflareinsights.com") {
		t.Fatalf("default CSP unexpectedly allows cloudflareinsights: %q", defaultCSP)
	}

	cfHandler := HeadersMiddleware(HeaderConfig{AllowCloudflareInsights: true})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	cfRes := httptest.NewRecorder()
	cfHandler.ServeHTTP(cfRes, httptest.NewRequest(http.MethodGet, "/", nil))
	cfCSP := cfRes.Header().Get("Content-Security-Policy")
	for _, want := range []string{
		"script-src 'self' https://static.cloudflareinsights.com;",
		"connect-src 'self' https://cloudflareinsights.com;",
	} {
		if !strings.Contains(cfCSP, want) {
			t.Fatalf("CSP missing %q: %s", want, cfCSP)
		}
	}
}
