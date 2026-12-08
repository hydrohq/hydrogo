package main

import (
	"sync"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/router"
)

// authAddon lets standalone enterprise authentication extensions (such as
// SAML 2.0 SSO or SCIM 2.0 provisioning) register routes and CSRF
// exemptions into cmd/hydro via init() without adding third-party SDKs to core.
type authAddon struct {
	Name            string
	Enabled         func(modules map[string]bool, cfg config.Config) bool
	CSRFExemptPaths func(modules map[string]bool, cfg config.Config) []string
	Routes          func(a *serveApp) []auth.HTTPRoute
}

var (
	authAddonsMu sync.RWMutex
	authAddons   []authAddon
)

func registerAuthAddon(addon authAddon) {
	authAddonsMu.Lock()
	defer authAddonsMu.Unlock()
	authAddons = append(authAddons, addon)
}

func snapshotAuthAddons() []authAddon {
	authAddonsMu.RLock()
	defer authAddonsMu.RUnlock()
	out := make([]authAddon, len(authAddons))
	copy(out, authAddons)
	return out
}

func addonAuthCSRFExemptPaths(modules map[string]bool, cfg config.Config) []string {
	var paths []string
	for _, addon := range snapshotAuthAddons() {
		if addon.Enabled != nil && !addon.Enabled(modules, cfg) {
			continue
		}
		if addon.CSRFExemptPaths != nil {
			paths = append(paths, addon.CSRFExemptPaths(modules, cfg)...)
		}
	}
	return paths
}

func (a *serveApp) addonAuthRoutes() []router.Route {
	var routes []router.Route
	for _, addon := range snapshotAuthAddons() {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if addon.Routes == nil {
			continue
		}
		for _, r := range addon.Routes(a) {
			access := router.Protected
			if r.Public {
				access = router.Public
			}
			routes = append(routes, router.Route{
				Pattern: r.Pattern,
				Access:  access,
				Handler: r.Handler,
			})
		}
	}
	return routes
}
