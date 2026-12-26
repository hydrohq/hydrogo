package main

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/modules/commerce"
	commercetransport "github.com/hydrohq/hydrogo/modules/commerce/transport"
)

// marketingAddon lets external marketing/attribution modules (such as Meta CAPI
// in hydrohq/hydro-modules) register themselves into cmd/hydro via init()
// without adding third-party integrations to the open core.
type marketingAddon struct {
	Name            string
	Enabled         func(modules map[string]bool, cfg config.Config) bool
	CSRFExemptPaths func(modules map[string]bool, cfg config.Config) []string
	Routes          func(a *serveApp, svc commerce.Service) []commercetransport.Route
	OnOrderPaid     func(ctx context.Context, a *serveApp, svc commerce.Service, order commerce.Order)
	StartWorker     func(ctx context.Context, a *serveApp, svc commerce.Service, db *sql.DB, logger *slog.Logger)
}

var (
	marketingAddonsMu sync.RWMutex
	marketingAddons   []marketingAddon
)

func registerMarketingAddon(addon marketingAddon) {
	marketingAddonsMu.Lock()
	defer marketingAddonsMu.Unlock()
	marketingAddons = append(marketingAddons, addon)
}

func snapshotMarketingAddons() []marketingAddon {
	marketingAddonsMu.RLock()
	defer marketingAddonsMu.RUnlock()
	out := make([]marketingAddon, len(marketingAddons))
	copy(out, marketingAddons)
	return out
}

func addonMarketingCSRFExemptPaths(modules map[string]bool, cfg config.Config) []string {
	var paths []string
	for _, addon := range snapshotMarketingAddons() {
		if addon.Enabled != nil && !addon.Enabled(modules, cfg) {
			continue
		}
		if addon.CSRFExemptPaths != nil {
			paths = append(paths, addon.CSRFExemptPaths(modules, cfg)...)
		}
	}
	return paths
}

func (a *serveApp) buildCommerceMarketingRoutes(svc commerce.Service) []commercetransport.Route {
	var routes []commercetransport.Route
	hasMeta := false
	for _, addon := range snapshotMarketingAddons() {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if addon.Routes == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(addon.Name), "meta") {
			hasMeta = true
		}
		routes = append(routes, addon.Routes(a, svc)...)
	}
	if !hasMeta {
		routes = append(routes, commercetransport.Route{
			Pattern:    "GET /api/v1/admin/commerce/marketing/meta",
			Protected:  true,
			Permission: commercetransport.PermissionRead,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				origin := strings.TrimRight(strings.TrimSpace(a.resolvedSiteURL()), "/")
				if origin == "" && r.Host != "" {
					scheme := "http"
					if a.cfg.Security.SecureCookies || r.TLS != nil {
						scheme = "https"
					}
					origin = scheme + "://" + r.Host
				}
				api.WriteData(w, http.StatusOK, map[string]any{
					"available":        false,
					"enabled":          false,
					"catalog_feed_url": origin + "/feeds/meta-catalog.xml",
					"google_feed_url":  origin + "/google-shopping.xml",
				}, nil)
			}),
		})
	}
	return routes
}

func (a *serveApp) runMarketingOrderPaidHooks(ctx context.Context, svc commerce.Service, order commerce.Order) {
	for _, addon := range snapshotMarketingAddons() {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if addon.OnOrderPaid != nil {
			addon.OnOrderPaid(ctx, a, svc, order)
		}
	}
}

func (a *serveApp) startMarketingWorkers(ctx context.Context, db *sql.DB, logger *slog.Logger) {
	if !a.modules["commerce"] || a.cfg.SafeMode || db == nil {
		return
	}
	svc := a.commerceService()
	for _, addon := range snapshotMarketingAddons() {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if addon.StartWorker != nil {
			addon.StartWorker(ctx, a, svc, db, logger)
		}
	}
}
