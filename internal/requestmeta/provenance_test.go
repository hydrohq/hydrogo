package requestmeta

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProvenanceMiddlewareStampsContext(t *testing.T) {
	t.Parallel()

	ext, err := NewIPExtractor(true, []string{"127.0.0.0/8"}, false)
	if err != nil {
		t.Fatal(err)
	}

	var got Provenance
	var ok bool
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok = ProvenanceFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	h := Middleware(ext)(ProvenanceMiddleware("node-1", "eu-central-1", func(*http.Request) string {
		return "tr"
	})(inner))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	req.RemoteAddr = "127.0.0.1:4444"
	req.Header.Set("X-Forwarded-For", "198.51.100.77")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if !ok {
		t.Fatal("expected provenance on request context")
	}
	if got.IP != "198.51.100.77" || got.Country != "TR" || got.Node != "node-1" || got.Region != "eu-central-1" {
		t.Fatalf("unexpected provenance: %+v", got)
	}
}
