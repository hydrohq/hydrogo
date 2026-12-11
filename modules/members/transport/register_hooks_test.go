package transport_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/members"
	"github.com/hydrohq/hydrogo/modules/members/transport"
)

func TestMemberRegisterHookErrorBoundary(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "member-hook.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	svc := members.Service{
		Members:     newMemoryMemberStore(),
		Sessions:    newMemorySessionStore(),
		ArgonParams: auth.DefaultArgon2Params,
		BeforeRegister: func(_ context.Context, email string) error {
			switch email {
			case "forbidden@example.com":
				return hydrogo.Forbidden("invite code required")
			case "raw@example.com":
				return errors.New("secret internal db detail")
			default:
				return nil
			}
		},
	}
	h := transport.Handler{
		Service: svc,
		Mobile:  &members.MobileAuthService{DB: db, Dialect: database.SQLite},
		DB:      db,
	}
	mux := http.NewServeMux()
	for _, route := range h.Routes() {
		mux.Handle(route.Pattern, route.Handler)
	}

	// 1. JSON /member/register surfaces HTTPError 403 cleanly.
	req := httptest.NewRequest(http.MethodPost, "/member/register", strings.NewReader(`{"email":"forbidden@example.com","password":"Amber-River7!Cedar"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload["message"] != "invite code required" {
		t.Fatalf("message = %v", payload["message"])
	}

	// 2. Form /member/register surfaces HTTPError 403 cleanly.
	form := url.Values{"email": {"forbidden@example.com"}, "password": {"Amber-River7!Cedar"}}
	reqForm := httptest.NewRequest(http.MethodPost, "/member/register", strings.NewReader(form.Encode()))
	reqForm.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recForm := httptest.NewRecorder()
	mux.ServeHTTP(recForm, reqForm)
	if recForm.Code != http.StatusForbidden || !strings.Contains(recForm.Body.String(), "invite code required") {
		t.Fatalf("form status=%d body=%q", recForm.Code, recForm.Body.String())
	}

	// 3. Mobile /api/v1/mobile/member/auth/register surfaces HTTPError 403 cleanly.
	reqMob := httptest.NewRequest(http.MethodPost, "/api/v1/mobile/member/auth/register", strings.NewReader(`{"email":"forbidden@example.com","password":"Amber-River7!Cedar","device_id":"d1","platform":"ios"}`))
	reqMob.Header.Set("Content-Type", "application/json")
	recMob := httptest.NewRecorder()
	mux.ServeHTTP(recMob, reqMob)
	if recMob.Code != http.StatusForbidden || !strings.Contains(recMob.Body.String(), "invite code required") {
		t.Fatalf("mobile status=%d body=%q", recMob.Code, recMob.Body.String())
	}

	// 4. Raw non-HTTPError must never leak internal error details.
	reqRaw := httptest.NewRequest(http.MethodPost, "/member/register", strings.NewReader(`{"email":"raw@example.com","password":"Amber-River7!Cedar"}`))
	reqRaw.Header.Set("Content-Type", "application/json")
	recRaw := httptest.NewRecorder()
	mux.ServeHTTP(recRaw, reqRaw)
	if recRaw.Code != http.StatusBadRequest || strings.Contains(recRaw.Body.String(), "secret internal db detail") {
		t.Fatalf("raw error leaked or wrong status: code=%d body=%q", recRaw.Code, recRaw.Body.String())
	}

	reqMobRaw := httptest.NewRequest(http.MethodPost, "/api/v1/mobile/member/auth/register", strings.NewReader(`{"email":"raw@example.com","password":"Amber-River7!Cedar","device_id":"d1","platform":"ios"}`))
	reqMobRaw.Header.Set("Content-Type", "application/json")
	recMobRaw := httptest.NewRecorder()
	mux.ServeHTTP(recMobRaw, reqMobRaw)
	if recMobRaw.Code != http.StatusServiceUnavailable || strings.Contains(recMobRaw.Body.String(), "secret internal db detail") {
		t.Fatalf("mobile raw error leaked: code=%d body=%q", recMobRaw.Code, recMobRaw.Body.String())
	}
}
