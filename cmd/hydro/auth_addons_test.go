package main

import (
	"net/http"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/router"
)

func TestAuthAddonRegistrationAndRoutes(t *testing.T) {
	authAddonsMu.Lock()
	orig := authAddons
	authAddons = nil
	authAddonsMu.Unlock()
	t.Cleanup(func() {
		authAddonsMu.Lock()
		authAddons = orig
		authAddonsMu.Unlock()
	})

	registerAuthAddon(authAddon{
		Name: "saml",
		Enabled: func(modules map[string]bool, cfg config.Config) bool {
			return modules["auth"] && hasLicenseFeature(cfg, "enterprise_sso")
		},
		CSRFExemptPaths: func(map[string]bool, config.Config) []string {
			return []string{"/auth/saml/acs"}
		},
		Routes: func(*serveApp) []auth.HTTPRoute {
			return []auth.HTTPRoute{
				{Pattern: "POST /auth/saml/acs", Public: true, Handler: http.NotFoundHandler()},
				{Pattern: "GET /api/v1/admin/sso/config", Public: false, Handler: http.NotFoundHandler()},
			}
		},
	})

	disabledApp := &serveApp{
		modules: map[string]bool{"auth": true},
		cfg:     config.Config{License: config.License{Required: true, Features: []string{"regional_tr"}}},
	}
	if len(addonAuthCSRFExemptPaths(disabledApp.modules, disabledApp.cfg)) != 0 || len(disabledApp.addonAuthRoutes()) != 0 {
		t.Fatal("expected SAML addon to be disabled when license lacks enterprise_sso")
	}

	enabledApp := &serveApp{
		modules: map[string]bool{"auth": true},
		cfg:     config.Config{License: config.License{Required: true, Features: []string{"enterprise_sso"}}},
	}
	exempt := addonAuthCSRFExemptPaths(enabledApp.modules, enabledApp.cfg)
	if len(exempt) != 1 || exempt[0] != "/auth/saml/acs" {
		t.Fatalf("unexpected CSRF exempt paths: %v", exempt)
	}
	routes := enabledApp.addonAuthRoutes()
	if len(routes) != 2 {
		t.Fatalf("expected 2 routes, got %d", len(routes))
	}
	if routes[0].Access != router.Public || routes[1].Access != router.Protected {
		t.Fatalf("unexpected route access levels: %+v", routes)
	}
}
