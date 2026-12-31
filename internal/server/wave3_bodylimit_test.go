package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hydrohq/hydrogo/internal/router"
)

func TestWave3RequestBodyLimitExemptions(t *testing.T) {
	echoOK := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	routes := []router.Route{
		{Pattern: "POST /api/v1/mcp", Access: router.Public, Handler: echoOK},
		{Pattern: "POST /api/v1/admin/workflows", Access: router.Public, Handler: echoOK},
		{Pattern: "POST /api/v1/generic", Access: router.Public, Handler: echoOK},
	}

	handler := NewHandler(Config{
		Routes:          routes,
		HTTPBodyLimit:   64 << 10,
		CSRFExemptPaths: []string{"/api/v1/mcp", "/api/v1/admin/workflows", "/api/v1/generic"},
	})
	oversize := bytes.Repeat([]byte("a"), 80<<10)

	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v1/mcp", http.StatusOK},
		{"/api/v1/admin/workflows", http.StatusOK},
		{"/api/v1/generic", http.StatusRequestEntityTooLarge},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(oversize))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("POST %s: got status %d, want %d (body=%s)", tc.path, rec.Code, tc.want, rec.Body.String())
		}
	}
}
