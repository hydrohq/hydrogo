package push

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
)

func TestPushClientConfigMobileAndUnsubscribeRoutes(t *testing.T) {
	repo := &memorySubscriptions{}
	disp := Dispatcher{Repository: repo, Web: &mockWebSender{pubKey: "pub-key-123"}}
	h := Handler{Dispatcher: disp}
	userCtx := func(r *http.Request) *http.Request {
		return r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: "u1", Role: auth.RoleAdmin, Active: true}))
	}

	// clientScript and config
	rec := httptest.NewRecorder()
	h.clientScript(rec, httptest.NewRequest(http.MethodGet, "/push/push-client.js", nil))
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("clientScript: code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = httptest.NewRecorder()
	h.config(rec, httptest.NewRequest(http.MethodGet, "/api/v1/push/config", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pub-key-123") {
		t.Fatalf("config: code=%d body=%q", rec.Code, rec.Body.String())
	}

	// subscribeWeb + unsubscribeWeb
	subBody := `{"endpoint":"https://push.example.test/sub/42","keys":{"auth":"abcdefgh1234","p256dh":"abcdefghijklmnopqrstuvwx123456"}}`
	rec = httptest.NewRecorder()
	h.subscribeWeb(rec, userCtx(httptest.NewRequest(http.MethodPost, "/api/v1/push/web/subscription", strings.NewReader(subBody))))
	if rec.Code != 204 {
		t.Fatalf("subscribeWeb code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.unsubscribeWeb(rec, userCtx(httptest.NewRequest(http.MethodDelete, "/api/v1/push/web/subscription", strings.NewReader(`{"endpoint":"https://push.example.test/sub/42"}`))))
	if rec.Code != 204 {
		t.Fatalf("unsubscribeWeb code=%d body=%s", rec.Code, rec.Body.String())
	}
	// Missing endpoint fails 400
	rec = httptest.NewRecorder()
	h.unsubscribeWeb(rec, userCtx(httptest.NewRequest(http.MethodDelete, "/api/v1/push/web/subscription", strings.NewReader(`{}`))))
	if rec.Code != 400 {
		t.Fatalf("empty unsubscribeWeb code=%d", rec.Code)
	}

	// subscribeMobile + unsubscribeMobile
	tok := strings.Repeat("t", 24)
	rec = httptest.NewRecorder()
	h.subscribeMobile(rec, userCtx(httptest.NewRequest(http.MethodPost, "/api/v1/push/mobile/subscription", strings.NewReader(`{"token":"`+tok+`"}`))))
	if rec.Code != 204 {
		t.Fatalf("subscribeMobile code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.unsubscribeMobile(rec, userCtx(httptest.NewRequest(http.MethodDelete, "/api/v1/push/mobile/subscription", strings.NewReader(`{"token":"`+tok+`"}`))))
	if rec.Code != 204 {
		t.Fatalf("unsubscribeMobile code=%d body=%s", rec.Code, rec.Body.String())
	}
	// Direct Dispatcher PublicKey & Unsubscribe validation
	if disp.PublicKey() != "pub-key-123" || (Dispatcher{}).PublicKey() != "" {
		t.Fatal("Dispatcher.PublicKey mismatch")
	}
	if err := disp.Unsubscribe(context.Background(), "", PlatformWeb, "https://x"); err == nil {
		t.Fatal("expected error for empty userID in Unsubscribe")
	}
	if client := webPushHTTPClient(); client == nil {
		t.Fatal("expected non-nil webPushHTTPClient")
	}
	// normalizeWebKeys wraps bare auth/p256dh keys with endpoint, and preserves existing shape.
	wrapped := normalizeWebKeys(Device{Platform: DevicePlatformWebPush, Token: "https://p.test/1", Keys: []byte(`{"auth":"a","p256dh":"p"}`)})
	if !strings.Contains(string(wrapped), `"endpoint":"https://p.test/1"`) {
		t.Fatalf("expected wrapped endpoint, got %s", string(wrapped))
	}
	nonWeb := normalizeWebKeys(Device{Platform: DevicePlatformFCM, Keys: []byte(`{"x":1}`)})
	if string(nonWeb) != `{"x":1}` {
		t.Fatalf("expected non-web keys unchanged, got %s", string(nonWeb))
	}
}

type mockWebSender struct{ pubKey string }

func (m *mockWebSender) PublicKey() string { return m.pubKey }
func (m *mockWebSender) Send(_ context.Context, _ Subscription, _ Message) error {
	return nil
}
