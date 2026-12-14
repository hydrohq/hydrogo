package main

import (
	"net/http"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/modules/ledger"
	ledgerstore "github.com/hydrohq/hydrogo/modules/ledger/repository/sqlstore"
	ledgertransport "github.com/hydrohq/hydrogo/modules/ledger/transport"
)

func (a *serveApp) ledgerService() ledger.Service {
	return ledger.Service{
		Repository: ledgerstore.Store{
			DB:                 a.db,
			Dialect:            a.cfg.Database.Dialect,
			RequireTenantScope: a.requireTenantScope,
		},
	}
}

// ledgerRoutes registers the double-entry accounting/ledger admin API.
// Always returns nil when the opt-in "ledger" module is off (AGENTS rule 5).
func (a *serveApp) ledgerRoutes() []router.Route {
	if !a.modules["ledger"] {
		return nil
	}
	handler := ledgertransport.Handler{
		Service: a.ledgerService(),
		AdminActorID: func(r *http.Request) string {
			if user := auth.UserFromContext(r.Context()); user != nil {
				return user.ID
			}
			return ""
		},
		RecordAudit: func(r *http.Request, action, target string) {
			if a.auditRecorder != nil {
				_ = a.auditRecorder.Record(r.Context(), action, target)
			}
		},
	}
	transportRoutes := handler.Routes()
	routes := make([]router.Route, 0, len(transportRoutes))
	for _, rt := range transportRoutes {
		access := router.Protected
		if !rt.Protected {
			access = router.Public
		}
		routes = append(routes, router.Route{
			Pattern:    rt.Pattern,
			Access:     access,
			Permission: rt.Permission,
			Handler:    rt.Handler,
		})
	}
	return routes
}
