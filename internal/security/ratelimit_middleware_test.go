package security

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimitMiddlewareHonorsTenantScopedLimiterAndFallbackScope(t *testing.T) {
	inner := NewAttemptLimiter(64, 2, time.Minute)
	scoped := TenantScopedRateLimiter{Inner: inner}

	mw := RateLimitMiddleware(RateLimitRule{
		Name:          "direct-checkout",
		Limiter:       scoped,
		Limit:         2,
		Window:        time.Minute,
		Message:       "Çok fazla istek.",
		FallbackScope: "default",
	})
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 1; i <= 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/public/direct-checkout", nil)
		req.RemoteAddr = "203.0.113.10:12345"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("attempt %d expected 200, got %d (%s)", i, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("X-RateLimit-Limit") != "2" {
			t.Fatalf("expected X-RateLimit-Limit=2, got %q", rec.Header().Get("X-RateLimit-Limit"))
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/public/direct-checkout", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt 3 expected 429, got %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("expected Retry-After=60, got %q", rec.Header().Get("Retry-After"))
	}
	var body ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("expected JSON error envelope, got %q (%v)", rec.Body.String(), err)
	}
	if body.Code != "too_many_requests" || body.Message != "Çok fazla istek." {
		t.Fatalf("unexpected error body: %+v", body)
	}
}
