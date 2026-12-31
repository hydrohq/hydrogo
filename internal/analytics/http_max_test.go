package analytics

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	v1 "github.com/hydrohq/hydrogo/extension/v1"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

type stubConsentStore struct {
	err     error
	id      string
	consent v1.AnalyticsConsent
}

func (s *stubConsentStore) SaveConsent(_ context.Context, id string, c v1.AnalyticsConsent) error {
	s.id, s.consent = id, c
	return s.err
}

type stubEventStore struct {
	called bool
	event  v1.AnalyticsEvent
}

func (s *stubEventStore) RecordEvent(_ context.Context, _, _ string, e v1.AnalyticsEvent) error {
	s.called, s.event = true, e
	return nil
}

type hijackWriter struct {
	*httptest.ResponseRecorder
	hijacked bool
	flushed  bool
}

func (h *hijackWriter) Flush() { h.flushed = true }
func (h *hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, bufio.NewReadWriter(bufio.NewReader(c1), bufio.NewWriter(c1)), nil
}

func TestContentViewMiddlewareAndStatusWriter(t *testing.T) {
	q := NewContentViewQueue(nil, 4, 1)
	base := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	// Nil queue or handler returns next unchanged.
	if ContentViewMiddleware(base, nil, "pages") == nil {
		t.Fatal("expected passthrough handler")
	}

	h := ContentViewMiddleware(base, q, "pages")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pages/en/about/html", nil)
	req.AddCookie(&http.Cookie{Name: ConsentCookie, Value: "cid-1"})
	req.AddCookie(&http.Cookie{Name: PurposeCookie, Value: "custom-v2"})
	scopeT1, _ := tenant.NewScope("t1", "t1")
	req = req.WithContext(tenant.WithScope(req.Context(), scopeT1))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || q.Dropped() != 0 {
		t.Fatalf("unexpected middleware result: code=%d dropped=%d", rec.Code, q.Dropped())
	}

	// Non-2xx response does not enqueue.
	badReq := httptest.NewRequest(http.MethodGet, "/bad", nil)
	badReq.AddCookie(&http.Cookie{Name: ConsentCookie, Value: "cid-1"})
	h.ServeHTTP(httptest.NewRecorder(), badReq)

	// Short path and missing cookie are safely ignored.
	shortReq := httptest.NewRequest(http.MethodGet, "/a/b", nil)
	shortReq.AddCookie(&http.Cookie{Name: ConsentCookie, Value: "cid-1"})
	h.ServeHTTP(httptest.NewRecorder(), shortReq)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/pages/en/about", nil))

	// Exercise statusWriter Flush, Hijack, Unwrap, post-hijack Write/WriteHeader/Flush.
	hw := &hijackWriter{ResponseRecorder: httptest.NewRecorder()}
	sw := &statusWriter{ResponseWriter: hw, status: http.StatusOK}
	sw.Flush()
	if !hw.flushed || sw.Unwrap() != hw {
		t.Fatal("statusWriter Flush/Unwrap mismatch")
	}
	conn, _, err := sw.Hijack()
	if err != nil {
		t.Fatalf("Hijack: %v", err)
	}
	_ = conn.Close()
	if _, err := sw.Write([]byte("x")); !errors.Is(err, http.ErrHijacked) {
		t.Fatalf("expected ErrHijacked, got %v", err)
	}
	sw.WriteHeader(http.StatusAccepted) // no-op after hijack
	sw.Flush()                          // no-op after hijack
	if q.Failed() != 0 {
		t.Fatalf("expected 0 failed jobs, got %d", q.Failed())
	}
	_ = q.Enqueue(ContentViewJob{ConsentID: "cid", Event: v1.ContentViewEvent{Day: time.Now().Format("2006-01-02")}})
}

func TestConsentHandlerAndContactClickHandler(t *testing.T) {
	store := &stubConsentStore{}
	ch := ConsentHandler(store, true)

	// Method rejected
	rec := httptest.NewRecorder()
	ch.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/consent", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", rec.Code)
	}
	// Bad decision rejected
	req := httptest.NewRequest(http.MethodPost, "/consent", strings.NewReader("decision=maybe"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	ch.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad decision status = %d", rec.Code)
	}
	// Revoke with safe return_to redirects with cookies
	form := url.Values{"decision": {string(v1.ConsentRevoked)}, "return_to": {"/privacy?ok=1"}}
	req = httptest.NewRequest(http.MethodPost, "/consent", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	ch.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || store.consent.RevokedAt == nil || rec.Header().Get("Location") != "/privacy?ok=1" {
		t.Fatalf("revoke redirect unexpected: code=%d loc=%q revoked=%v", rec.Code, rec.Header().Get("Location"), store.consent.RevokedAt)
	}
	// Store error returns 503
	store.err = errors.New("down")
	req = httptest.NewRequest(http.MethodPost, "/consent", strings.NewReader("decision=granted"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	ch.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("store error status = %d", rec.Code)
	}
	// Unsafe return paths blocked
	for _, bad := range []string{"//evil.com", "https://evil.com", "/\\evil", "/ok\nheader"} {
		if got := safeConsentReturnPath(bad); got != "" {
			t.Fatalf("safeConsentReturnPath(%q) = %q, want empty", bad, got)
		}
	}

	// ContactClickHandler
	evStore := &stubEventStore{}
	cch := ContactClickHandler(evStore)
	rec = httptest.NewRecorder()
	cch.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/click", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET click status = %d", rec.Code)
	}
	for _, action := range []string{"call", "whatsapp", "other"} {
		req = httptest.NewRequest(http.MethodPost, "/click", strings.NewReader("action="+action))
		req.Host = "site.test"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "https://site.test")
		req.AddCookie(&http.Cookie{Name: ConsentCookie, Value: "cid"})
		req.AddCookie(&http.Cookie{Name: PurposeCookie, Value: DefaultPurpose})
		rec = httptest.NewRecorder()
		cch.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("click %s status = %d", action, rec.Code)
		}
	}
	if !evStore.called || evStore.event.Type != v1.AnalyticsContactWhatsApp {
		t.Fatalf("expected whatsapp event recorded, got %+v", evStore)
	}
	// Cross-site blocked silently
	cross := httptest.NewRequest(http.MethodPost, "/click", strings.NewReader("action=call"))
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = httptest.NewRecorder()
	cch.ServeHTTP(rec, cross)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("cross-site status = %d", rec.Code)
	}
}
