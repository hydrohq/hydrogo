package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func FuzzRouterMatch(f *testing.F) {
	seeds := []string{
		"/api/v1/health",
		"/api/v1/admin/users",
		"/api/v1/content/posts/123",
		"/../../etc/passwd",
		"//double//slash",
		"/api/v1/%ZZ",
		"/",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	handler, err := New([]Route{
		{Pattern: "GET /api/v1/health", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })},
		{Pattern: "GET /api/v1/admin/users", Access: Protected, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })},
		{Pattern: "GET /api/v1/content/{type}/{id}", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })},
	}, func(r *http.Request) bool { return r.Header.Get("X-Auth") == "ok" })
	if err != nil {
		f.Fatalf("router.New: %v", err)
	}

	f.Fuzz(func(t *testing.T, rawPath string) {
		if rawPath == "" || strings.ContainsAny(rawPath, " \r\n\x00") {
			return
		}
		if rawPath[0] != '/' {
			rawPath = "/" + rawPath
		}
		req, err := http.NewRequest(http.MethodGet, "http://example.test"+rawPath, nil)
		if err != nil {
			return
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		// Protected admin routes must never return 200 without auth header.
		if strings.HasPrefix(req.URL.Path, "/api/v1/admin/") && rec.Code == http.StatusOK {
			t.Fatalf("unauthenticated admin path returned 200: %q", req.URL.Path)
		}
	})
}
