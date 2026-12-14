package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCSRFMiddlewareSkipsOnlyVersionedMobileAPI(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := CSRFMiddleware(false, nil)(next)

	mobile := httptest.NewRecorder()
	handler.ServeHTTP(mobile, httptest.NewRequest(http.MethodPost, "/api/v1/mobile/auth/refresh", nil))
	if mobile.Code != http.StatusNoContent {
		t.Fatalf("mobile status = %d, want %d", mobile.Code, http.StatusNoContent)
	}

	authMobile := httptest.NewRecorder()
	handler.ServeHTTP(authMobile, httptest.NewRequest(http.MethodPost, "/api/v1/auth/mobile/refresh", nil))
	if authMobile.Code != http.StatusNoContent {
		t.Fatalf("auth mobile status = %d, want %d", authMobile.Code, http.StatusNoContent)
	}

	bearerMobile := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/push/devices", nil)
	req.Header.Set("Authorization", "Bearer mat_0123456789abcdef0123456789abcdef")
	handler.ServeHTTP(bearerMobile, req)
	if bearerMobile.Code != http.StatusNoContent {
		t.Fatalf("bearer mat_ status = %d, want %d", bearerMobile.Code, http.StatusNoContent)
	}

	xapiMobile := httptest.NewRecorder()
	xapiReq := httptest.NewRequest(http.MethodPost, "/api/v1/push/devices", nil)
	xapiReq.Header.Set("X-API-Key", "mat_0123456789abcdef0123456789abcdef")
	handler.ServeHTTP(xapiMobile, xapiReq)
	if xapiMobile.Code != http.StatusForbidden {
		t.Fatalf("x-api-key with mat_ must not bypass CSRF: status = %d", xapiMobile.Code)
	}

	browser := httptest.NewRecorder()
	handler.ServeHTTP(browser, httptest.NewRequest(http.MethodPost, "/api/v1/pages", nil))
	if browser.Code != http.StatusForbidden {
		t.Fatalf("browser status = %d, want %d", browser.Code, http.StatusForbidden)
	}
}
