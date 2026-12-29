package bffproxy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/security/bffsession"
	"github.com/hydrohq/hydrogo/internal/testhttp"
)

type sessionStub struct {
	cookie string
	err    error
}

func (s sessionStub) CoreCookie(context.Context, *http.Request) (string, error) {
	return s.cookie, s.err
}

type csrfStub struct{ err error }

func (s csrfStub) Validate(context.Context, *http.Request) error { return s.err }

func TestHandlerUsesServerSessionAndStripsBrowserBoundary(t *testing.T) {
	const coreURL = "http://127.0.0.1:19211"
	client := testhttp.Client(testhttp.Handlers{"127.0.0.1:19211": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Cookie"); got != "hydro_session=server" {
			t.Fatalf("core cookie = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Fatalf("authorization leaked: %q", got)
		}
		if got := r.Header.Get("Origin"); got != "" {
			t.Fatalf("origin leaked: %q", got)
		}
		w.Header().Set("Set-Cookie", "hydro_session=core-secret; HttpOnly")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})})
	origin, err := url.Parse(coreURL)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "http://bff.local/api/v1/pages", nil)
	request.Header.Set("Cookie", "bff_session=browser")
	request.Header.Set("Origin", "https://frontend.example")
	recorder := httptest.NewRecorder()
	Handler{CoreOrigin: origin, Client: client, Sessions: sessionStub{cookie: "hydro_session=server"}}.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Body.String() != `{"ok":true}` {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Set-Cookie") != "" {
		t.Fatal("core Set-Cookie leaked to browser")
	}
}

func TestHandlerRequiresCSRFForMutations(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "http://bff.local/api/v1/pages", nil)
	recorder := httptest.NewRecorder()
	Handler{Sessions: sessionStub{cookie: "server"}}.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}

	recorder = httptest.NewRecorder()
	Handler{Sessions: sessionStub{cookie: "server"}, CSRF: csrfStub{err: errors.New("bad")}}.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestHandlerBoundsResponse(t *testing.T) {
	const coreURL = "http://127.0.0.1:19212"
	client := testhttp.Client(testhttp.Handlers{"127.0.0.1:19212": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "12345") })})
	origin, _ := url.Parse(coreURL)
	request := httptest.NewRequest(http.MethodGet, "http://bff.local/api/v1/pages", nil)
	recorder := httptest.NewRecorder()
	Handler{CoreOrigin: origin, Client: client, Sessions: sessionStub{cookie: "server"}, MaxResponseBytes: 4}.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadGateway)
	}
}

func TestHandlerBoundsRequest(t *testing.T) {
	const coreURL = "http://127.0.0.1:19213"
	client := testhttp.Client(testhttp.Handlers{"127.0.0.1:19213": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	})})
	origin, _ := url.Parse(coreURL)
	request := httptest.NewRequest(http.MethodPost, "http://bff.local/api/v1/pages", bytes.NewReader([]byte("12345")))
	recorder := httptest.NewRecorder()
	Handler{CoreOrigin: origin, Client: client, Sessions: sessionStub{cookie: "server"}, CSRF: csrfStub{}, MaxRequestBytes: 4}.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestHandlerAndSessionStoreMutationFlow(t *testing.T) {
	const coreURL = "http://127.0.0.1:19214"
	client := testhttp.Client(testhttp.Handlers{"127.0.0.1:19214": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "hydro_session=server" {
			t.Fatalf("core cookie = %q", r.Header.Get("Cookie"))
		}
		if r.Header.Get("Origin") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("browser boundary header crossed into Core")
		}
		w.WriteHeader(http.StatusNoContent)
	})})
	origin, _ := url.Parse(coreURL)
	store, err := bffsession.New(bffsession.Config{CookieName: "bff_sid", TTL: time.Minute, MaxEntries: 4, Secure: true})
	if err != nil {
		t.Fatal(err)
	}
	cookieRecorder := httptest.NewRecorder()
	csrf, err := store.Create(context.Background(), cookieRecorder, "hydro_session=server")
	if err != nil {
		t.Fatal(err)
	}
	setCookie := cookieRecorder.Header().Get("Set-Cookie")
	cookiePair := setCookie[:strings.Index(setCookie, ";")]
	request := httptest.NewRequest(http.MethodPost, "https://frontend.example/api/v1/member/commerce/cart/items", bytes.NewBufferString(`{"product_id":"p1"}`))
	request.Header.Set("Cookie", cookiePair)
	request.Header.Set("Origin", "https://frontend.example")
	request.Header.Set("X-CSRF-Token", csrf)
	recorder := httptest.NewRecorder()
	Handler{CoreOrigin: origin, Client: client, Sessions: store, CSRF: store}.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestDefaultProxyHTTPClientBoundsTimeoutAndStopsRedirects(t *testing.T) {
	if defaultProxyHTTPClient.Timeout <= 0 {
		t.Fatalf("expected positive default proxy timeout, got %v", defaultProxyHTTPClient.Timeout)
	}
	leaked := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = true
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer origin.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, origin.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", "hydro_session=secret")
	resp, err := defaultProxyHTTPClient.Do(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302 without following redirect", resp.StatusCode)
	}
	if leaked {
		t.Fatal("defaultProxyHTTPClient followed redirect and risked leaking Core cookie")
	}
}
