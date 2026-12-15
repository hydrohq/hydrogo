package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/notify"
)

type memDeviceRepo struct {
	mu      sync.Mutex
	devices map[string]Device
}

func newMemDeviceRepo() *memDeviceRepo {
	return &memDeviceRepo{devices: map[string]Device{}}
}

func (r *memDeviceRepo) UpsertDevice(_ context.Context, d Device) (Device, error) {
	if err := d.NormalizeAndValidate(); err != nil {
		return Device{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, existing := range r.devices {
		if existing.Platform == d.Platform && existing.Token == d.Token {
			delete(r.devices, id)
		}
	}
	r.devices[d.ID] = d
	return d, nil
}

func (r *memDeviceRepo) ListDevices(_ context.Context, ptype, pid string) ([]Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Device
	for _, d := range r.devices {
		if d.PrincipalType == ptype && d.PrincipalID == pid && d.DisabledAt == nil {
			out = append(out, d)
		}
	}
	return out, nil
}

func (r *memDeviceRepo) DeleteDevice(_ context.Context, ptype, pid, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.devices[id]
	if !ok || d.PrincipalType != ptype || d.PrincipalID != pid {
		return ErrDeviceNotFound
	}
	delete(r.devices, id)
	return nil
}

func (r *memDeviceRepo) DisableDevice(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.devices, id)
	return nil
}

type captureSender struct {
	mu       sync.Mutex
	messages []Message
	err      error
}

func (s *captureSender) Send(_ context.Context, _ Subscription, m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, m)
	return s.err
}

func generateTestAPNSKeyPEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func TestAPNSSenderAndInvalidTokenDetection(t *testing.T) {
	var authHeader, topicHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		topicHeader = r.Header.Get("apns-topic")
		if strings.HasSuffix(r.URL.Path, "deadtoken1234567890") {
			w.WriteHeader(http.StatusGone)
			return
		}
		if strings.HasSuffix(r.URL.Path, "badtoken1234567890") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"reason":"BadDeviceToken"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sender, err := NewAPNSSender(APNSConfig{
		KeyID:         "KEY123",
		TeamID:        "TEAM123",
		BundleID:      "dev.hydrogo.app",
		PrivateKeyPEM: generateTestAPNSKeyPEM(t),
		Endpoint:      srv.URL,
	}, srv.Client())
	if err != nil {
		t.Fatalf("NewAPNSSender: %v", err)
	}

	if err := sender.Send(context.Background(), Subscription{Endpoint: "validtoken1234567890"}, Message{Title: "Hi", Body: "Test"}); err != nil {
		t.Fatalf("valid APNs send failed: %v", err)
	}
	if !strings.HasPrefix(authHeader, "bearer ") || topicHeader != "dev.hydrogo.app" {
		t.Fatalf("unexpected APNs headers auth=%q topic=%q", authHeader, topicHeader)
	}
	if err := sender.Send(context.Background(), Subscription{Endpoint: "deadtoken1234567890"}, Message{Title: "Hi", Body: "Test"}); !errors.Is(err, ErrInvalidSubscription) {
		t.Fatalf("expected ErrInvalidSubscription on 410, got %v", err)
	}
	if err := sender.Send(context.Background(), Subscription{Endpoint: "badtoken1234567890"}, Message{Title: "Hi", Body: "Test"}); !errors.Is(err, ErrInvalidSubscription) {
		t.Fatalf("expected ErrInvalidSubscription on 400 BadDeviceToken, got %v", err)
	}
}

func TestPushChannelPrivacyModeAndAutoDisable(t *testing.T) {
	repo := newMemDeviceRepo()
	_, err := repo.UpsertDevice(context.Background(), Device{
		ID:            "pdev_ok",
		PrincipalType: PrincipalStaff,
		PrincipalID:   "usr_1",
		Platform:      DevicePlatformAPNs,
		Token:         "apns-valid-device-token-123456",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.UpsertDevice(context.Background(), Device{
		ID:            "pdev_bad",
		PrincipalType: PrincipalStaff,
		PrincipalID:   "usr_1",
		Platform:      DevicePlatformFCM,
		Token:         "fcm-expired-device-token-123456",
	})
	if err != nil {
		t.Fatal(err)
	}

	apns := &captureSender{}
	fcm := &captureSender{err: ErrInvalidSubscription}
	ch := PushChannel{Devices: repo, APNS: apns, FCM: fcm, PrivacyMode: true}

	if !ch.Supports(notify.ChannelPush) || ch.Supports(notify.ChannelEmail) {
		t.Fatal("PushChannel channel support mismatch")
	}

	res, err := ch.SendNotification(context.Background(), notify.NotificationRequest{
		Channel:   notify.ChannelPush,
		Recipient: "usr_1",
		Subject:   "Appointment",
		Body:      "Sensitive clinical note for patient",
		Metadata:  map[string]string{"url": "/admin/records/secret"},
	})
	if err != nil || res.Status != notify.DeliveryStatusSent {
		t.Fatalf("SendNotification failed: res=%+v err=%v", res, err)
	}
	if len(apns.messages) != 1 || apns.messages[0].Body != PrivacyRedactedBody || apns.messages[0].URL != "" {
		t.Fatalf("expected PrivacyMode redaction, got %+v", apns.messages)
	}
	remaining, _ := repo.ListDevices(context.Background(), PrincipalStaff, "usr_1")
	if len(remaining) != 1 || remaining[0].ID != "pdev_ok" {
		t.Fatalf("expected invalid FCM device auto-disabled, remaining=%+v", remaining)
	}
}

func TestHTTPUnifiedPushDeviceEndpoints(t *testing.T) {
	repo := newMemDeviceRepo()
	h := Handler{Devices: repo}
	mux := http.NewServeMux()
	for _, rt := range h.Routes() {
		mux.Handle(rt.Pattern, rt.Handler)
	}

	ctx := auth.WithUser(context.Background(), &auth.User{ID: "usr_9", Role: auth.RoleEditor, Active: true})

	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/push/devices", bytes.NewBufferString(`{"platform":"apns","token":"apns-token-abcdefgh123456","device_name":"Clinic iPad"}`)).WithContext(ctx)
	regRes := httptest.NewRecorder()
	mux.ServeHTTP(regRes, regReq)
	if regRes.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/push/devices = %d: %s", regRes.Code, regRes.Body.String())
	}
	var regOut struct {
		Data struct {
			Device Device `json:"device"`
		} `json:"data"`
	}
	if err := json.Unmarshal(regRes.Body.Bytes(), &regOut); err != nil {
		t.Fatal(err)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/push/devices", nil).WithContext(ctx)
	listRes := httptest.NewRecorder()
	mux.ServeHTTP(listRes, listReq)
	if listRes.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/push/devices = %d", listRes.Code)
	}

	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/push/devices/"+regOut.Data.Device.ID, nil).WithContext(ctx)
	delRes := httptest.NewRecorder()
	mux.ServeHTTP(delRes, delReq)
	if delRes.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/push/devices/{id} = %d: %s", delRes.Code, delRes.Body.String())
	}
}

func TestAPNsDeviceTokenValidationAndPathEscape(t *testing.T) {
	for _, bad := range []string{
		"short-token",
		"valid.prefix/../escape-token",
		"valid-token-with?query=1",
		"valid token with spaces",
		"valid-token-with-#fragment",
	} {
		device := Device{Platform: DevicePlatformAPNs, PrincipalID: "staff-1", Token: bad}
		if err := device.NormalizeAndValidate(); !errors.Is(err, ErrInvalidDevice) {
			t.Fatalf("APNs token %q error = %v, want ErrInvalidDevice", bad, err)
		}
	}
	valid := Device{Platform: DevicePlatformAPNs, PrincipalID: "staff-1", Token: "apns_valid.Token-1234567890"}
	if err := valid.NormalizeAndValidate(); err != nil {
		t.Fatalf("valid APNs token rejected: %v", err)
	}
	if escaped := url.PathEscape("/../?x=1"); strings.Contains(escaped, "/") || strings.Contains(escaped, "?") {
		t.Fatalf("path escape did not neutralize token: %q", escaped)
	}
}
