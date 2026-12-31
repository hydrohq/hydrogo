package main

import (
	"net/http"
	"strings"
	"time"

	pushservice "github.com/hydrohq/hydrogo/internal/push"
	"github.com/hydrohq/hydrogo/internal/router"
)

// authRoutes registers the admin auth API.
func (a *serveApp) authRoutes() []router.Route {
	routes := append([]router.Route{}, a.authHTTP.RouterRoutes()...)
	for i := range routes {
		if strings.HasPrefix(routes[i].Pattern, "GET /auth/oauth/") {
			next := routes[i].Handler
			routes[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !a.isOAuthProviderEnabled(r.Context(), r.PathValue("provider")) {
					http.NotFound(w, r)
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}
	routes = append(routes, a.addonAuthRoutes()...)
	return routes
}

func (a *serveApp) pushRoutes() []router.Route {
	// Safe mode leaves the dispatcher unset even when the module is enabled.
	if !a.modules["push"] || a.pushDispatcher == nil {
		return nil
	}
	pushDispatcher, newRateLimiter := a.pushDispatcher, a.newRateLimiter
	return (pushservice.Handler{Dispatcher: *pushDispatcher, Devices: pushDispatcher.Devices, Limiter: newRateLimiter(3, time.Minute), Audit: a.auditRecorder, Logger: a.logger}).Routes()
}

func (a *serveApp) memberRoutes() []router.Route {
	if !enabledModuleSet(a.cfg.Modules)["members"] {
		return nil
	}
	routes := a.memberHTTP.Routes()
	if a.memberOAuthHTTP != nil {
		for _, route := range a.memberOAuthHTTP.Routes() {
			if strings.HasPrefix(route.Pattern, "GET /member/oauth/") {
				next := route.Handler
				route.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !a.isOAuthProviderEnabled(r.Context(), r.PathValue("provider")) {
						http.NotFound(w, r)
						return
					}
					next.ServeHTTP(w, r)
				})
			}
			routes = append(routes, route)
		}
	}
	return routes
}
