package security

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCSRFMiddlewareRejectsMalformedAPIKeyWithValidBearer(t *testing.T) {
	reached := false
	handler := CSRFMiddleware(false, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/content/messages", strings.NewReader(`{}`))
	req.Header.Set("X-API-Key", "invalid")
	req.Header.Set("Authorization", "Bearer hyd_adm_testkey1234567890")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if reached || rec.Code != http.StatusForbidden {
		t.Fatalf("malformed X-API-Key must not fall through to Bearer for CSRF bypass: reached=%v status=%d", reached, rec.Code)
	}
}
