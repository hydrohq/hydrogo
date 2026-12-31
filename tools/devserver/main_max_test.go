package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDevserverHelpersMax(t *testing.T) {
	// noStore middleware.
	rec := httptest.NewRecorder()
	noStore(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", rec.Header().Get("Cache-Control"))
	}

	// envBoolDisabled.
	t.Setenv("HYDRO_DEV_FLAG", "false")
	if !envBoolDisabled("HYDRO_DEV_FLAG") {
		t.Fatal("expected false to be disabled")
	}
	t.Setenv("HYDRO_DEV_FLAG", "1")
	if envBoolDisabled("HYDRO_DEV_FLAG") {
		t.Fatal("expected 1 to be enabled")
	}

	// injectClient skips non-HTML and injects before </body> or appends.
	nonHTML := &http.Response{Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader("{}"))}
	if err := injectClient(nonHTML); err != nil {
		t.Fatalf("injectClient json: %v", err)
	}
	html := &http.Response{Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader("<html><body>hi</body></html>"))}
	if err := injectClient(html); err != nil {
		t.Fatalf("injectClient html: %v", err)
	}
	out, _ := io.ReadAll(html.Body)
	if !strings.Contains(string(out), clientPath) {
		t.Fatalf("expected client script injected: %q", string(out))
	}
	frag := &http.Response{Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("<p>fragment</p>"))}
	if err := injectClient(frag); err != nil {
		t.Fatalf("injectClient fragment: %v", err)
	}
	outFrag, _ := io.ReadAll(frag.Body)
	if !strings.Contains(string(outFrag), clientPath) {
		t.Fatalf("expected client script appended: %q", string(outFrag))
	}

	// serveClient and serveStyles.
	recJS := httptest.NewRecorder()
	serveClient(recJS, httptest.NewRequest(http.MethodGet, clientPath, nil))
	if !strings.Contains(recJS.Header().Get("Content-Type"), "javascript") || recJS.Body.Len() == 0 {
		t.Fatalf("unexpected serveClient response: %q", recJS.Header().Get("Content-Type"))
	}
	recCSS := httptest.NewRecorder()
	serveStyles(recCSS, httptest.NewRequest(http.MethodGet, stylePath, nil))
	if !strings.Contains(recCSS.Header().Get("Content-Type"), "text/css") || recCSS.Body.Len() == 0 {
		t.Fatalf("unexpected serveStyles response: %q", recCSS.Header().Get("Content-Type"))
	}
}
