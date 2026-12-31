package push

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
)

func TestDeviceValidationAndSenderConstructors(t *testing.T) {
	// NormalizeAndValidate rejects invalid platform/token/keys combinations.
	for _, bad := range []Device{
		{Platform: "blackberry", Token: strings.Repeat("a", 24)},
		{Platform: DevicePlatformFCM, Token: "short"},
		{Platform: DevicePlatformAPNs, Token: "not-hex-token-not-hex-token-123456"},
		{Platform: DevicePlatformWebPush, Token: "http://insecure.test/push"},
		{Platform: DevicePlatformWebPush, Token: "https://valid.test/push", Keys: []byte(`{bad`)},
	} {
		if err := bad.NormalizeAndValidate(); err == nil {
			t.Fatalf("expected validation error for %+v", bad)
		}
	}

	// Valid APNs device passes.
	apns := Device{PrincipalType: "staff", PrincipalID: "u1", Platform: DevicePlatformAPNs, Token: strings.Repeat("ab", 32)}
	if err := apns.NormalizeAndValidate(); err != nil {
		t.Fatalf("valid APNs failed: %v", err)
	}
	fcm := Device{PrincipalType: "member", PrincipalID: "m1", Platform: DevicePlatformFCM, Token: strings.Repeat("f", 24)}
	if err := fcm.NormalizeAndValidate(); err != nil {
		t.Fatalf("valid FCM failed: %v", err)
	}
	web := Device{PrincipalType: "staff", PrincipalID: "u1", Platform: DevicePlatformWebPush, Token: "https://push.example.test/sub/1", Keys: []byte(`{"auth":"abcdefgh1234","p256dh":"abcdefghijklmnopqrstuvwx123456"}`)}
	if err := web.NormalizeAndValidate(); err != nil {
		t.Fatalf("valid WebPush failed: %v", err)
	}

	// NewAPNSSender and NewFCMSender reject incomplete config cleanly.
	if _, err := NewAPNSSender(APNSConfig{}, nil); err == nil {
		t.Fatal("expected NewAPNSSender error on empty config")
	}
	if _, err := NewFCMSender(nil, nil); err == nil {
		t.Fatal("expected NewFCMSender error on empty credentials")
	}

	// registerDevice / unregisterDevice / listDevices paths.
	h := Handler{Devices: &stubDeviceRepo{}}
	rec := httptest.NewRecorder()
	h.registerDevice(rec, httptest.NewRequest(http.MethodPost, "/api/v1/push/devices", strings.NewReader(`{}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth registerDevice = %d", rec.Code)
	}
	userCtx := func(r *http.Request) *http.Request {
		return r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: "u1", Role: auth.RoleAdmin, Active: true}))
	}
	rec = httptest.NewRecorder()
	h.registerDevice(rec, userCtx(httptest.NewRequest(http.MethodPost, "/api/v1/push/devices", strings.NewReader(`{bad`))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad JSON registerDevice = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.listDevices(rec, userCtx(httptest.NewRequest(http.MethodGet, "/api/v1/push/devices", nil)))
	if rec.Code != http.StatusOK {
		t.Fatalf("listDevices = %d", rec.Code)
	}
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/push/devices/dev-1", nil)
	delReq.SetPathValue("id", "dev-1")
	rec = httptest.NewRecorder()
	h.unregisterDevice(rec, userCtx(delReq))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unregisterDevice = %d", rec.Code)
	}
}

type stubDeviceRepo struct{}

func (s *stubDeviceRepo) UpsertDevice(_ context.Context, d Device) (Device, error) {
	d.ID = "dev-1"
	return d, nil
}
func (s *stubDeviceRepo) ListDevices(_ context.Context, _, _ string) ([]Device, error) {
	return nil, nil
}
func (s *stubDeviceRepo) DeleteDevice(_ context.Context, _, _, _ string) error { return nil }
func (s *stubDeviceRepo) DisableDevice(_ context.Context, _ string) error      { return nil }
