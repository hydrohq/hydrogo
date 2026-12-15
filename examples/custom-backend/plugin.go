// Package custombackend demonstrates how an external Go module imports
// github.com/hydrohq/hydrogo to add synchronous registration validation,
// collection record enrichment, custom HTTP endpoints, and scheduled jobs
// without touching HydroGo core or internal packages.
package custombackend

import (
	"context"
	"net/http"
	"strings"

	"github.com/hydrohq/hydrogo"
)

func init() {
	hydrogo.Register(func(app *hydrogo.App) {
		if err := Register(app, ""); err != nil {
			panic(err)
		}
	})
}

// Register attaches invite-only signup, order tagging, a member quote route,
// and an inventory sync cron job onto app.
func Register(app *hydrogo.App, allowedDomain string) error {
	app.OnBeforeMemberRegister(func(_ context.Context, e *hydrogo.MemberRegisterEvent) error {
		if allowedDomain != "" && !strings.HasSuffix(strings.ToLower(e.Email), "@"+strings.ToLower(allowedDomain)) {
			return hydrogo.Forbidden("registration requires an @" + allowedDomain + " email address")
		}
		return nil
	})

	app.OnBeforeRecordCreate("orders", func(_ context.Context, e *hydrogo.RecordEvent) error {
		if code, _ := e.Data["code"].(string); strings.TrimSpace(code) == "" {
			return hydrogo.Unprocessable("order code is required", map[string]string{"code": "required"})
		}
		e.Data["source"] = "custom-backend"
		return nil
	})

	if err := app.Route("POST /api/v1/custom/quote", hydrogo.RequireMember(), func(w http.ResponseWriter, r *http.Request) {
		member, _ := hydrogo.MemberFromContext(r.Context())
		var input struct {
			Quantity int `json:"quantity"`
		}
		if !hydrogo.DecodeJSON(w, r, &input, 16<<10) {
			return
		}
		if input.Quantity < 1 {
			hydrogo.WriteError(w, r, http.StatusUnprocessableEntity, "quantity must be positive", map[string]string{"quantity": "min"})
			return
		}
		hydrogo.WriteData(w, http.StatusOK, map[string]any{
			"member_email": member.Email,
			"quantity":     input.Quantity,
			"unit_cents":   990,
			"total_cents":  input.Quantity * 990,
		}, nil)
	}); err != nil {
		return err
	}

	return app.Cron("inventory-sync", "0 * * * *", func(ctx context.Context, rt *hydrogo.Runtime) error {
		if rt != nil && rt.Logger() != nil {
			rt.Logger().InfoContext(ctx, "running custom inventory sync")
		}
		return nil
	})
}
