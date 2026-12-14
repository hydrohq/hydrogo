package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
)

func TestMobileBearerAuthCSRFBypassAndPushDeviceRegistryE2E(t *testing.T) {
	t.Setenv("HYDRO_PUSH_VAPID_PUBLIC_KEY", "BTestPublicKey0123456789abcdefghijklmnopqrstuvwxyz")
	t.Setenv("HYDRO_PUSH_VAPID_PRIVATE_KEY", "test-private-key-0123456789")
	t.Setenv("HYDRO_PUSH_VAPID_SUBJECT", "mailto:push@example.test")

	app, ts := newWorkflowTestServer(t, nil, []string{"auth", "push"}, nil)
	client := ts.Client()

	editor, err := app.authSvc.CreateUser(context.Background(), "mob-e2e@example.com", "Amber-River7!Cedar", auth.RoleEditor)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := app.authSvc.CreateUser(context.Background(), "mob-e2e-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	adminSessTok, _, err := app.authSvc.CreateSession(context.Background(), admin.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Mobile login with zero cookies or CSRF tokens.
	loginResp, err := client.Post(
		ts.URL+"/api/v1/auth/mobile/login",
		"application/json",
		strings.NewReader(`{"email":"mob-e2e@example.com","password":"Amber-River7!Cedar","device_id":"e2e-ios-1","device_name":"iPhone","platform":"ios"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("mobile login status = %d", loginResp.StatusCode)
	}
	var pair auth.TokenPair
	if err := json.NewDecoder(loginResp.Body).Decode(&pair); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pair.AccessToken, "mat_") {
		t.Fatalf("expected mat_ access token, got %q", pair.AccessToken)
	}

	doBearer := func(method, targetURL, body, token string, extraCookie string) *http.Response {
		req, reqErr := http.NewRequest(method, targetURL, strings.NewReader(body))
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if extraCookie != "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: extraCookie})
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			t.Fatal(doErr)
		}
		return resp
	}

	// 2. Register push device with Bearer mat_ token (POST with zero CSRF cookie).
	regResp := doBearer(http.MethodPost, ts.URL+"/api/v1/push/devices", `{"platform":"apns","token":"apns-e2e-token-1234567890","device_name":"iPhone"}`, pair.AccessToken, "")
	defer regResp.Body.Close()
	if regResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/push/devices = %d", regResp.StatusCode)
	}
	var regOut struct {
		Data struct {
			Device struct {
				ID string `json:"id"`
			} `json:"device"`
		} `json:"data"`
	}
	if err := json.NewDecoder(regResp.Body).Decode(&regOut); err != nil {
		t.Fatal(err)
	}

	// 3. Invalid mat_ Bearer token must never fall back to admin session cookie.
	badResp := doBearer(http.MethodGet, ts.URL+"/api/v1/admin/account/devices", "", "mat_bad_token_1234567890", adminSessTok)
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when mat_ invalid even with cookie, got %d", badResp.StatusCode)
	}

	// 4. Delete registered push device and logout via /api/v1/auth/mobile/logout.
	delResp := doBearer(http.MethodDelete, ts.URL+"/api/v1/push/devices/"+regOut.Data.Device.ID, "", pair.AccessToken, "")
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/push/devices/{id} = %d", delResp.StatusCode)
	}

	outResp := doBearer(http.MethodPost, ts.URL+"/api/v1/auth/mobile/logout", `{"device_id":"e2e-ios-1"}`, pair.AccessToken, "")
	outResp.Body.Close()
	if outResp.StatusCode != http.StatusNoContent {
		t.Fatalf("POST /api/v1/auth/mobile/logout = %d", outResp.StatusCode)
	}

	// 5. After logout, the old access token is immediately rejected.
	afterResp := doBearer(http.MethodGet, ts.URL+"/api/v1/admin/account/devices", "", pair.AccessToken, "")
	afterResp.Body.Close()
	if afterResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", afterResp.StatusCode)
	}
	_ = editor
}
