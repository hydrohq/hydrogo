package bffproxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type stubStore struct {
	csrfErr   error
	createErr error
	cookie    string
	revoked   bool
}

func (s *stubStore) Create(context.Context, http.ResponseWriter, string) (string, error) {
	if s.createErr != nil {
		return "", s.createErr
	}
	return "csrf-123", nil
}
func (s *stubStore) CoreCookie(context.Context, *http.Request) (string, error) {
	if s.cookie == "" {
		return "", ErrMissingSession
	}
	return s.cookie, nil
}
func (s *stubStore) Validate(context.Context, *http.Request) error { return s.csrfErr }
func (s *stubStore) Revoke(context.Context, http.ResponseWriter, *http.Request) {
	s.revoked = true
}

type denyLimiter struct{}

func (denyLimiter) Allow(string) bool { return false }

func TestAuthAndProxyBranchesMax(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/login":
			if r.FormValue("email") == "fail@example.com" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.FormValue("email") == "nocookie@example.com" {
				w.WriteHeader(http.StatusOK)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "hydro_session", Value: "sess-abc"})
			w.WriteHeader(http.StatusOK)
		case "/auth/logout":
			if r.Header.Get("Cookie") == "hydro_session=fail-logout" {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/api/v1/items":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/v1/big":
			_, _ = w.Write([]byte(strings.Repeat("x", 64)))
		}
	}))
	defer upstream.Close()
	origin, _ := url.Parse(upstream.URL)

	// AuthHandler Login branches.
	ah := AuthHandler{CoreOrigin: origin, Store: &stubStore{}}
	rec := httptest.NewRecorder()
	ah.Login(rec, httptest.NewRequest(http.MethodGet, "/login", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	(AuthHandler{CoreOrigin: origin}).Login(rec, httptest.NewRequest(http.MethodPost, "/login", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("email=a@b.c&password=pw"))
	req.Header.Set("Authorization", "Bearer bad")
	ah.Login(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on Authorization header, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	limited := AuthHandler{CoreOrigin: origin, Store: &stubStore{}, LoginLimiter: denyLimiter{}}
	req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("email=a@b.c&password=pw"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	limited.Login(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rec.Code)
	}

	for _, tc := range []struct {
		email string
		code  int
		store *stubStore
	}{
		{"fail@example.com", http.StatusUnauthorized, &stubStore{}},
		{"nocookie@example.com", http.StatusBadGateway, &stubStore{}},
		{"ok@example.com", http.StatusServiceUnavailable, &stubStore{createErr: errors.New("down")}},
		{"ok@example.com", http.StatusOK, &stubStore{}},
	} {
		rec = httptest.NewRecorder()
		h := AuthHandler{CoreOrigin: origin, Store: tc.store}
		req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("email="+tc.email+"&password=pw&mfa_code=123456"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h.Login(rec, req)
		if rec.Code != tc.code {
			t.Fatalf("login(%s) = %d, want %d", tc.email, rec.Code, tc.code)
		}
	}

	// AuthHandler Logout branches.
	rec = httptest.NewRecorder()
	ah.Logout(rec, httptest.NewRequest(http.MethodGet, "/logout", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 logout, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	(AuthHandler{CoreOrigin: origin}).Logout(rec, httptest.NewRequest(http.MethodPost, "/logout", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 logout, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	(AuthHandler{CoreOrigin: origin, Store: &stubStore{csrfErr: errors.New("bad")}}).Logout(rec, httptest.NewRequest(http.MethodPost, "/logout", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 logout, got %d", rec.Code)
	}
	failStore := &stubStore{cookie: "hydro_session=fail-logout"}
	rec = httptest.NewRecorder()
	(AuthHandler{CoreOrigin: origin, Store: failStore}).Logout(rec, httptest.NewRequest(http.MethodPost, "/logout", nil))
	if rec.Code != http.StatusBadGateway || !failStore.revoked {
		t.Fatalf("expected 502 + revoked on upstream logout error, got %d revoked=%v", rec.Code, failStore.revoked)
	}
	okStore := &stubStore{cookie: "hydro_session=ok"}
	rec = httptest.NewRecorder()
	(AuthHandler{CoreOrigin: origin, Store: okStore}).Logout(rec, httptest.NewRequest(http.MethodPost, "/logout", nil))
	if rec.Code != http.StatusNoContent || !okStore.revoked {
		t.Fatalf("expected 204 + revoked, got %d revoked=%v", rec.Code, okStore.revoked)
	}

	// Invalid CoreOrigin returns error.
	if _, err := (AuthHandler{}).callCore(context.Background(), http.MethodGet, "/x", nil, "", ""); err == nil {
		t.Fatal("expected invalid core origin error")
	}

	// Handler ServeHTTP error branches.
	p := Handler{CoreOrigin: origin, Sessions: &stubStore{cookie: "hydro_session=ok"}, CSRF: &stubStore{}, MaxRequestBytes: 8, MaxResponseBytes: 16}
	rec = httptest.NewRecorder()
	p.ServeHTTP(rec, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on nil req, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	(Handler{CoreOrigin: origin}).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/items", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 missing csrf, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/items", strings.NewReader("0123456789")))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/big", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 oversized response, got %d", rec.Code)
	}
}
