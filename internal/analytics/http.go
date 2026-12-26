package analytics

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	v1 "github.com/hydrohq/hydrogo/extension/v1"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const (
	ConsentCookie  = "hydro_analytics_consent_id"
	PurposeCookie  = "hydro_analytics_purpose"
	DefaultPurpose = "content-views-v1"
)

// ContentViewMiddleware records only successful public content responses when
// the browser carries a current, opaque consent cookie. It never blocks the
// content response; queue pressure is observable through Dropped().
func ContentViewMiddleware(next http.Handler, queue *ContentViewQueue, contentType string) http.Handler {
	if next == nil || queue == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.status < 200 || rec.status >= 300 {
			return
		}
		consent, err := r.Cookie(ConsentCookie)
		if err != nil || strings.TrimSpace(consent.Value) == "" {
			return
		}
		purpose := DefaultPurpose
		if cookie, cookieErr := r.Cookie(PurposeCookie); cookieErr == nil && cookie.Value != "" {
			purpose = cookie.Value
		}
		id := strings.Trim(r.URL.Path, "/")
		parts := strings.Split(id, "/")
		if len(parts) < 4 {
			return
		}
		contentID, locale := parts[len(parts)-1], parts[len(parts)-2]
		if contentID == "html" && len(parts) >= 5 {
			contentID, locale = parts[len(parts)-2], parts[len(parts)-3]
		}
		tenantID := "default"
		if scope, scopeErr := tenant.FromContext(r.Context()); scopeErr == nil {
			tenantID = scope.TenantID
		}
		_ = queue.Enqueue(ContentViewJob{ConsentID: consent.Value, PurposeVersion: purpose, Event: v1.ContentViewEvent{Day: time.Now().UTC().Format("2006-01-02"), TenantID: tenantID, ContentType: contentType, ContentID: contentID, Locale: locale}})
	})
}

type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	hijacked    bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.hijacked || w.wroteHeader {
		return
	}
	w.status = code
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.hijacked {
		return 0, http.ErrHijacked
	}
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusWriter) Flush() {
	if w.hijacked {
		return
	}
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.hijacked = true
		if !w.wroteHeader {
			w.status = http.StatusSwitchingProtocols
			w.wroteHeader = true
		}
	}
	return conn, rw, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type ConsentStore interface {
	SaveConsent(context.Context, string, v1.AnalyticsConsent) error
}

// ConsentHandler is an explicit opt-in endpoint. The opaque cookie is random
// and only its digest is persisted by the SQL store.
func ConsentHandler(store ConsentStore, secure bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		decision := v1.ConsentDecision(strings.TrimSpace(r.FormValue("decision")))
		if decision != v1.ConsentGranted && decision != v1.ConsentRevoked && decision != v1.ConsentRejected {
			http.Error(w, "invalid decision", http.StatusBadRequest)
			return
		}
		id := ""
		if cookie, err := r.Cookie(ConsentCookie); err == nil {
			id = cookie.Value
		}
		if id == "" {
			raw := make([]byte, 24)
			if _, err := rand.Read(raw); err != nil {
				http.Error(w, "consent unavailable", 500)
				return
			}
			id = hex.EncodeToString(raw)
		}
		consent := v1.AnalyticsConsent{Decision: decision, PurposeVersion: DefaultPurpose, DecidedAt: time.Now().UTC()}
		if decision == v1.ConsentRevoked {
			now := time.Now().UTC()
			consent.RevokedAt = &now
		}
		if err := store.SaveConsent(r.Context(), id, consent); err != nil {
			http.Error(w, "consent unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		http.SetCookie(w, &http.Cookie{Name: ConsentCookie, Value: id, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: 31536000})             // #nosec G124 -- Secure follows the secure_cookies setting (off only for plain-HTTP development); the cookie is HttpOnly and SameSite
		http.SetCookie(w, &http.Cookie{Name: PurposeCookie, Value: DefaultPurpose, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: 31536000}) // #nosec G124 -- Secure follows the secure_cookies setting (off only for plain-HTTP development); the cookie is HttpOnly and SameSite
		if returnTo := safeConsentReturnPath(r.FormValue("return_to")); returnTo != "" {
			http.Redirect(w, r, returnTo, http.StatusSeeOther) // #nosec G710 -- return_to passes safeConsentReturnPath: a same-site absolute path only
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func safeConsentReturnPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.ContainsAny(value, "\\\r\n\x00") {
		return ""
	}
	u, err := url.ParseRequestURI(value)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" || !strings.HasPrefix(u.Path, "/") {
		return ""
	}
	return u.RequestURI()
}

type AggregateEventStore interface {
	RecordEvent(context.Context, string, string, v1.AnalyticsEvent) error
}

// ContactClickHandler records only consented, daily aggregate call/WhatsApp
// clicks. It accepts no page URL, account ID, IP, or visitor identifier.
func ContactClickHandler(store AggregateEventStore) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "same-site" && site != "none" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		consent, err := r.Cookie(ConsentCookie)
		if err != nil || consent.Value == "" || store == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		purpose := DefaultPurpose
		if cookie, err := r.Cookie(PurposeCookie); err == nil && cookie.Value != "" {
			purpose = cookie.Value
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if err := r.ParseForm(); err != nil && err != io.EOF {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		typ := v1.AnalyticsEventType("")
		switch r.FormValue("action") {
		case "call":
			typ = v1.AnalyticsContactCall
		case "whatsapp":
			typ = v1.AnalyticsContactWhatsApp
		default:
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = store.RecordEvent(r.Context(), consent.Value, purpose, v1.AnalyticsEvent{Type: typ, Day: time.Now().UTC().Format("2006-01-02")})
		w.WriteHeader(http.StatusNoContent)
	})
}
