package security

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/requestmeta"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

// RateLimitRule configures declarative per-route request throttling.
// It always evaluates limiters through AllowForRequest so tenant-scoped
// limiters never hit the raw Allow(string) fail-closed trap.
type RateLimitRule struct {
	Name          string
	Limiter       RateLimiter
	Limit         int
	Window        time.Duration
	Message       string
	FallbackScope string
	KeyFunc       func(*http.Request) string
	SkipFunc      func(*http.Request) bool
}

// RateLimitMiddleware wraps next with consistent IP extraction, tenant/platform
// scope forwarding, standard Retry-After / X-RateLimit-* headers, and JSON
// error envelopes for API callers.
func RateLimitMiddleware(rule RateLimitRule) func(http.Handler) http.Handler {
	window := rule.Window
	if window <= 0 {
		window = time.Minute
	}
	msg := strings.TrimSpace(rule.Message)
	if msg == "" {
		msg = "too many requests"
	}
	windowSeconds := int64(math.Ceil(window.Seconds()))
	if windowSeconds < 1 {
		windowSeconds = 1
	}

	return func(next http.Handler) http.Handler {
		if rule.Limiter == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rule.SkipFunc != nil && rule.SkipFunc(r) {
				next.ServeHTTP(w, r)
				return
			}

			keyPart := ""
			if rule.KeyFunc != nil {
				keyPart = strings.TrimSpace(rule.KeyFunc(r))
			}
			if keyPart == "" {
				keyPart = requestmeta.ClientIP(r)
			}
			key := keyPart
			if rule.Name != "" {
				key = rule.Name + ":" + keyPart
			}

			ctx := r.Context()
			if rule.FallbackScope != "" {
				if _, err := tenant.FromContext(ctx); err != nil {
					if scope, sErr := tenant.NewScope(rule.FallbackScope, rule.FallbackScope); sErr == nil {
						ctx = tenant.WithScope(ctx, scope)
					}
				}
			}

			if rule.Limit > 0 {
				w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", rule.Limit))
				w.Header().Set("X-RateLimit-Window", fmt.Sprintf("%d", windowSeconds))
			}

			if !AllowForRequest(rule.Limiter, ctx, key) {
				WriteRateLimitedForRequest(w, r, msg, window)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// WriteRateLimitedForRequest writes a 429 response with Retry-After, returning
// the standard JSON error envelope for /api/ and JSON callers or plain text otherwise.
func WriteRateLimitedForRequest(w http.ResponseWriter, r *http.Request, message string, retryAfter time.Duration) {
	seconds := int64(math.Ceil(retryAfter.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", fmt.Sprintf("%d", seconds))
	wantsJSON := r != nil && (strings.HasPrefix(r.URL.Path, "/api/") || strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json"))
	if !wantsJSON {
		http.Error(w, message, http.StatusTooManyRequests)
		return
	}
	reqID := ""
	if r != nil {
		reqID = strings.TrimSpace(w.Header().Get("X-Request-ID"))
		if reqID == "" {
			reqID = strings.TrimSpace(r.Header.Get("X-Request-ID"))
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusTooManyRequests)
	_ = json.NewEncoder(w).Encode(ErrorResponse{
		Code:      "too_many_requests",
		Message:   message,
		RequestID: reqID,
	})
}
