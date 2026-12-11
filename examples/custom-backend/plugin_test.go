package custombackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo"
)

func TestCustomBackendPluginUsesOnlyPublicSDK(t *testing.T) {
	app := hydrogo.New()
	if err := Register(app, "acme.test"); err != nil {
		t.Fatal(err)
	}

	err := app.RunBeforeMemberRegister(context.Background(), &hydrogo.MemberRegisterEvent{Email: "user@other.test"})
	var httpErr *hydrogo.HTTPError
	if !errors.As(err, &httpErr) || httpErr.HTTPStatus() != http.StatusForbidden {
		t.Fatalf("expected 403 HTTPError, got %v", err)
	}

	if err := app.RunBeforeMemberRegister(context.Background(), &hydrogo.MemberRegisterEvent{Email: "alice@acme.test"}); err != nil {
		t.Fatalf("expected allowed domain to pass, got %v", err)
	}

	recEvent := &hydrogo.RecordEvent{Collection: "orders", Data: map[string]any{"code": "ORD-1"}}
	if err := app.RunBeforeRecordCreate(context.Background(), recEvent); err != nil {
		t.Fatal(err)
	}
	if recEvent.Data["source"] != "custom-backend" {
		t.Fatalf("expected hook enrichment, got %v", recEvent.Data)
	}

	routes := app.Routes()
	if len(routes) != 1 || routes[0].Access != hydrogo.AccessMember {
		t.Fatalf("unexpected routes: %+v", routes)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/custom/quote", strings.NewReader(`{"quantity":3}`))
	req = req.WithContext(hydrogo.WithMemberContext(req.Context(), hydrogo.MemberPrincipal{ID: "m1", Email: "alice@acme.test"}))
	rec := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total_cents":2970`) {
		t.Fatalf("quote route status=%d body=%s", rec.Code, rec.Body.String())
	}

	if len(app.CronJobs()) != 1 {
		t.Fatalf("expected 1 cron job")
	}
}
