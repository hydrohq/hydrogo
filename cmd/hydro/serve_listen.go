package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hydrohq/hydrogo/internal/audit"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	adminstudiosql "github.com/hydrohq/hydrogo/internal/adminstudio/sqlstore"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/geolocation"
	"github.com/hydrohq/hydrogo/internal/mailer"
	"github.com/hydrohq/hydrogo/internal/observability"
	outboxstore "github.com/hydrohq/hydrogo/internal/outbox/sqlstore"
	"github.com/hydrohq/hydrogo/internal/requestmeta"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/webhooks"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/site"
)

// listen builds the server configuration and serves it as a single CGI
// request, a FastCGI listener or the standalone HTTP(S) server.
func (a *serveApp) listen(routes []router.Route) error {
	serverConfig, err := a.serverConfig(append(routes, a.mailerRoutes()...))
	if err != nil {
		return err
	}
	if a.opts.cgi {
		handler := server.NewHandler(serverConfig)
		handler = server.StaticDiskCacheMiddleware(server.StaticCacheOptions{
			BaseDir:       a.staticCacheDir,
			SessionCookie: auth.SessionCookieName,
		})(handler)

		// 2. Comprehensive Lazy Cron runner for CGI request lifecycles
		handler = server.LazyCron(handler, a.cgiLazyCron)
		if os.Getenv("REQUEST_METHOD") != "" {
			return server.ServeCGI(handler)
		}
		// Under Apache mod_fcgid or FastCGI wrapper, REQUEST_METHOD is not present
		// in process environment but supplied over FastCGI protocol on standard input.
		return server.ServeFastCGIStdin(a.ctx, handler, serverConfig.ShutdownTimeout)
	}
	if a.opts.fastCGI {
		if a.opts.fastCGIAddress != "" {
			return server.ServeFastCGI(a.ctx, "tcp", a.opts.fastCGIAddress, serverConfig)
		}
		handler := server.NewHandler(serverConfig)
		handler = server.StaticDiskCacheMiddleware(server.StaticCacheOptions{
			BaseDir:       a.staticCacheDir,
			SessionCookie: auth.SessionCookieName,
		})(handler)
		handler = server.LazyCron(handler, a.cgiLazyCron)
		return server.ServeFastCGIStdin(a.ctx, handler, serverConfig.ShutdownTimeout)
	}
	return server.Serve(a.ctx, serverConfig)
}

// cgiLazyCron runs scheduled work at the end of CGI requests, where no
// background workers exist.
func (a *serveApp) cgiLazyCron(cronCtx context.Context) {
	cfg, db, modules := a.cfg, a.db, a.modules
	staticCacheDir, sessionStore, webhookEndpoints := a.staticCacheDir, a.sessionStore, a.webhookEndpoints
	// Bounded cron context
	cronCtx, cancel := context.WithTimeout(cronCtx, 5*time.Second)
	defer cancel()

	// A. Scheduled news publications
	if modules["news"] && !cfg.SafeMode {
		published := false
		if err := a.newsWorker.EnqueueDue(cronCtx, db, time.Now().UTC()); err == nil {
			for i := 0; i < 4; i++ {
				worked, err := a.newsWorker.RunOnce(cronCtx, "cgi-lazy-cron", time.Now().UTC())
				if err != nil || !worked {
					break
				}
				published = true
			}
		}
		if published && staticCacheDir != "" {
			_ = server.PurgeStaticDiskCache(staticCacheDir)
		}
	}

	// B. Session cleanup
	if sessionStore != nil {
		_, _ = sessionStore.DeleteExpired(cronCtx, time.Now().UTC())
	}
	if a.memberSessions != nil {
		_, _ = a.memberSessions.DeleteExpired(cronCtx, time.Now().UTC())
	}
	if a.mobileAuthHTTP.Mobile != nil {
		_, _ = a.mobileAuthHTTP.Mobile.DeleteExpired(cronCtx, time.Now().UTC())
	}

	// C. Outbox webhook dispatch
	if !cfg.SafeMode && len(webhookEndpoints) > 0 {
		outboxWorker := webhooks.Worker{
			DB:           db,
			Store:        outboxstore.Store{Dialect: cfg.Database.Dialect, RequireTenantScope: a.requireTenantScope},
			TenantScopes: a.tenantScopes,
			Dispatcher:   webhooks.Dispatcher{Endpoints: webhookEndpoints},
			WorkerID:     "cgi-lazy-cron",
			Lease:        10 * time.Second,
			RetryAfter:   30 * time.Second,
		}
		_, _ = outboxWorker.RunOnce(cronCtx, time.Now().UTC())
	}
	if !cfg.SafeMode && modules["forms"] && modules["pages"] && a.smtpSender != nil {
		_, _ = runAdminWeeklyDigestOnce(cronCtx, time.Now(), db, a.transactioner, adminstudiosql.Store{Dialect: cfg.Database.Dialect}, a.userStore, a.spoolStore, a.tenantScopes, a.requireTenantScope, modules["analytics"], modules["members"])
		_, _ = a.mailWorker.RunOnce(cronCtx)
	}
}

// mailerRoutes are the e-mail verification routes (admin-only; the handler
// checks the admin role).
func (a *serveApp) mailerRoutes() []router.Route {
	cfg, modules, smtpSender := a.cfg, a.modules, a.smtpSender
	userStore, auditRecorder := a.userStore, a.auditRecorder
	newRateLimiter := a.newRateLimiter
	var routes []router.Route
	if smtpSender != nil && modules["auth"] {
		verifyNotifier := auth.EmailVerificationNotifierFunc(func(notifyCtx context.Context, email, link string) error {
			return (mailer.NotificationSender{Sender: smtpSender}).SendEmailVerification(notifyCtx, email, link)
		})
		verificationHandler := auth.EmailVerificationHandler{Service: auth.EmailVerificationService{Users: userStore, Tokens: userStore}, Transactions: a.transactioner, Notifier: verifyNotifier, PublicOrigin: cfg.HTTP.PublicOrigin, Limiter: newRateLimiter(3, time.Hour), AdminUsers: userStore, Audit: auditRecorder}
		routes = append(routes, verificationHandler.Routes()...)
	}
	return routes
}

// serverConfig assembles server.Config: security headers, panic reporting,
// maintenance mode and readiness checks.
// readiness is the check behind /readyz and the admin health endpoint.
// health is the active database ping behind /healthz.
func (a *serveApp) health(checkCtx context.Context) error {
	if a.db == nil {
		return nil
	}
	return a.db.PingContext(checkCtx)
}

func (a *serveApp) readiness(checkCtx context.Context) error {
	if err := a.db.PingContext(checkCtx); err != nil {
		return err
	}
	return database.CheckCompatibilityForModules(checkCtx, a.db, a.cfg.Database.Dialect, migrations.FS, enabledModuleSet(a.cfg.Modules))
}

func (a *serveApp) serverConfig(routes []router.Route) (server.Config, error) {
	cfg, db, modules := a.cfg, a.db, a.modules
	siteStore, authHTTP, budget := a.siteStore, a.authHTTP, a.budget
	sitePins := cfg.SiteSettingPins()
	var panicReporter *observability.SentryReporter
	if cfg.Observability.SentryDSN != "" {
		var err error
		panicReporter, err = observability.NewSentryReporter(cfg.Observability.SentryDSN, nil, 64)
		if err != nil {
			return server.Config{}, fmt.Errorf("Sentry configuration: %w", err)
		}
		a.onClose(func() error { panicReporter.Close(); return nil })
	}
	clientIP, err := requestmeta.NewIPExtractor(cfg.HTTP.BehindProxy, cfg.HTTP.TrustedProxies, cfg.HTTP.TrustCFConnectingIP)
	if err != nil {
		return server.Config{}, err
	}
	egressMode := cfg.Security.Egress.Mode
	if cfg.Sandbox.Enabled && strings.TrimSpace(egressMode) == "" {
		egressMode = string(security.EgressAirgapped)
	}
	egressPolicy, err := security.NewEgressPolicy(egressMode, cfg.Security.Egress.AllowedHosts)
	if err != nil {
		return server.Config{}, fmt.Errorf("egress security policy: %w", err)
	}
	security.SetDefaultEgressPolicy(egressPolicy)
	countryLookup, err := a.configureGeoLookup()
	if err != nil {
		return server.Config{}, err
	}
	adminFence, err := security.NewAdminFence(cfg.Security.AdminAllowedCIDRs, cfg.Security.AdminAllowedCountries, func(r *http.Request, _ netip.Addr) string {
		if countryLookup == nil {
			return ""
		}
		return countryLookup(r)
	})
	if err != nil {
		return server.Config{}, fmt.Errorf("admin security fence: %w", err)
	}
	return server.Config{
		ClientIP:        clientIP,
		AdminFence:      adminFence,
		SandboxGuard:    security.NewSandboxGuard(cfg.Sandbox.Enabled, cfg.Sandbox.BlockDestructive),
		NodeID:          cfg.Security.NodeID,
		Region:          cfg.Security.Region,
		CountryLookup:   countryLookup,
		Address:         cfg.HTTP.Address,
		SafeMode:        cfg.SafeMode,
		AutoTLS:         cfg.HTTP.AutoTLS,
		TLSHost:         cfg.HTTP.Domain,
		TLSCacheDir:     filepath.Join(filepath.Dir(cfg.Media.Dir), "certs"),
		RealtimeHub:     a.realtimeHub,
		PublicHTMLCache: a.publicHTMLCache,
		ShutdownTimeout: budget.ShutdownTimeout,
		AuthSvc:         a.authSvc,
		Metrics:         a.metrics,
		Logger:          a.logger,
		OnPanic: func(ctx context.Context, request *http.Request, panicType string, stack []byte) {
			if panicReporter != nil {
				panicReporter.CapturePanic(ctx, request, panicType, stack)
			}
		},
		OnHTTPError: func(request *http.Request, status int) {
			if panicReporter != nil {
				panicReporter.CaptureHTTPError(request, status)
			}
		},
		EnableHSTS:              cfg.Security.EnableHSTS,
		AllowCloudflareInsights: cfg.HTTP.TrustCFConnectingIP,
		SecurityHeadersPreset:   cfg.Security.HeadersPreset,
		AdminSupport:            adminstudio.SupportConfig{Enabled: cfg.AdminSupport.Enabled, AgencyName: cfg.AdminSupport.AgencyName, Email: cfg.AdminSupport.Email, Phone: cfg.AdminSupport.Phone, WhatsAppURL: cfg.AdminSupport.WhatsAppURL, SLABadge: cfg.AdminSupport.SLABadge, GuideURL: cfg.AdminSupport.GuideURL, SafeModeActive: cfg.SafeMode, SiteModuleEnabled: modules["site"], CommerceModuleEnabled: modules["commerce"], CollectionsModuleEnabled: modules["collections"], Modules: modules},
		AdminSupportResolver: func(r *http.Request) adminstudio.SupportConfig {
			if !modules["site"] {
				return adminstudio.SupportConfig{}
			}
			setting, found, err := resolveSiteSetting(r.Context(), sitePins, siteStore, db, site.StaffNoticeSettingKey)
			if err != nil || !found {
				return adminstudio.SupportConfig{}
			}
			notice := site.StaffBroadcastNoticeFromSetting(setting)
			if !notice.ActiveAt(time.Now().UTC()) {
				return adminstudio.SupportConfig{}
			}
			return adminstudio.SupportConfig{StaffNoticeActive: true, StaffNoticeMessage: notice.Message, StaffNoticeSeverity: notice.Severity, StaffNoticeDismissKey: notice.DismissKey()}
		},
		IPBlocklist:          a.ipBlocklist,
		AnomalyFilterEnabled: cfg.Security.EnableAnomalyFilter,
		AnomalyBypassPaths:   cfg.Security.AnomalyBypassPaths,
		CSRFExemptPaths:      append(append(append(append(append(append(append(append(commerceCSRFExemptPaths(modules, cfg.Commerce), paymentsCSRFExemptPaths(modules, cfg)...), addonPaymentsCSRFExemptPaths(modules, cfg)...), shippingCSRFExemptPaths(modules, cfg)...), addonShippingCSRFExemptPaths(modules, cfg)...), addonMarketingCSRFExemptPaths(modules, cfg)...), addonAuthCSRFExemptPaths(modules, cfg)...), a.customExtensionCSRFExemptPaths()...), "/api/v1/public/onboard", "/api/v1/public/waitlist", "/api/v1/webhooks/shopier", "/api/payments/shopier/callback", "/api/v1/payments/shopier/callback"),
		CSRFSkipCookieFor: func(r *http.Request) bool {
			// Skip CSRF cookie for public static/informational endpoints so caches can cache them.
			p := r.URL.Path
			return p == "/" || p == "/welcome" || p == "/robots.txt" || p == "/sitemap.xml" || p == "/google-shopping.xml" || p == "/api/v1/commerce/google-shopping.xml" || p == "/feeds/meta-catalog.xml" || p == "/api/v1/commerce/feeds/meta-catalog.xml" || p == "/llms.txt" || p == "/healthz" || cloudCSRFSkipPath(p)
		},
		OnSecurityAnomaly: func(r *http.Request, rule string) {
			if authHTTP.Audit != nil {
				target := rule + " from " + requestmeta.ClientIP(r)
				details, _ := json.Marshal(map[string]any{
					"ip":         requestmeta.ClientIP(r),
					"user_agent": r.UserAgent(),
					"method":     r.Method,
					"path":       r.URL.Path,
					"query":      r.URL.RawQuery,
					"rule":       rule,
					"status":     http.StatusForbidden,
				})
				if detailed, ok := authHTTP.Audit.(auth.DetailedAuditRecorder); ok {
					_ = detailed.RecordDetails(r.Context(), "security.request_rejected", target, nil, details)
				} else {
					_ = authHTTP.Audit.Record(r.Context(), "security.request_rejected", target)
				}
			}
		},
		AdminRequestAudit:   adminRequestAudit(cfg.Audit.LogRequestBodies, authHTTP.Audit, a.logger),
		SecureCookie:        cfg.Security.SecureCookies,
		HTTPBodyLimit:       budget.HTTPBodyBytes,
		MaxInFlightRequests: budget.MaxInFlightHTTP,
		PublicOrigin:        cfg.HTTP.PublicOrigin,
		PublicAPIOrigins:    cfg.Security.PublicAPIOrigins,
		Maintenance: server.MaintenanceConfig{
			Enabled: func(r *http.Request) bool {
				if !modules["site"] {
					return false
				}
				maintenance, found, err := resolveMaintenanceSetting(r.Context(), sitePins, siteStore, db, a.logger)
				return err == nil && found && maintenance.ActiveAt(time.Now().UTC())
			},
			Allowlist: func(r *http.Request) []string {
				if !modules["site"] {
					return nil
				}
				maintenance, found, err := resolveMaintenanceSetting(r.Context(), sitePins, siteStore, db, a.logger)
				if err != nil || !found {
					return nil
				}
				return maintenance.Allowlist
			},
			PreviewKey: func(r *http.Request, key string) bool {
				if !modules["site"] || len(key) < 16 || len(key) > 128 {
					return false
				}
				maintenance, found, err := resolveMaintenanceSetting(r.Context(), sitePins, siteStore, db, a.logger)
				return err == nil && found && maintenance.AllowsPreviewKey(key)
			},
			SecureCookie: cfg.Security.SecureCookies,
		},
		TenantResolver: a.tenantResolver,
		TenantGovernor: a.tenantGovernor,
		Routes:         routes,
		Ready:          a.readiness,
		Health:         a.health,
	}, nil
}

// adminRequestAudit returns the request-body audit middleware when the
// operator enabled audit.log_request_bodies, and nil otherwise.
func adminRequestAudit(enabled bool, recorder auth.AuditRecorder, logger *slog.Logger) func(http.Handler) http.Handler {
	detailed, ok := recorder.(auth.DetailedAuditRecorder)
	if !enabled || !ok {
		return nil
	}
	return audit.RequestLog{
		Recorder: detailed,
		// Uploads are multipart and skipped by content type; these endpoints are
		// high-volume reports from the admin UI itself, not user actions.
		SkipPath: func(path string) bool { return path == "/api/v1/admin/client-errors" },
		// A dropped audit write is itself worth knowing about: the chain's
		// "tamper-evident" guarantee depends on writes actually landing.
		OnWriteError: func(err error) {
			if logger != nil {
				logger.Error("admin request audit write failed", "error", err)
			}
		},
	}.Middleware
}

func (a *serveApp) configureGeoLookup() (func(*http.Request) string, error) {
	cfg := a.cfg
	proxyRanges, err := geolocation.ParseTrustedProxyRanges(cfg.GeoIP.TrustedProxyCIDRs)
	if err != nil {
		return nil, fmt.Errorf("configure security geolocation: %w", err)
	}
	resolver := geolocation.Resolver{TrustedProxyRanges: proxyRanges}
	if cfg.GeoIP.DatabasePath != "" {
		geoDB, openErr := geolocation.OpenMaxMind(cfg.GeoIP.DatabasePath)
		if openErr != nil {
			return nil, fmt.Errorf("open security geolocation database: %w", openErr)
		}
		a.onClose(func() error { _ = geoDB.Close(); return nil })
		resolver.Database = geoDB
	}
	if resolver.Database == nil && len(proxyRanges) == 0 && len(cfg.Security.AdminAllowedCountries) == 0 && !cfg.HTTP.TrustCFConnectingIP {
		return nil, nil
	}
	return func(r *http.Request) string {
		if ip, parseErr := netip.ParseAddr(strings.TrimSpace(requestmeta.ClientIP(r))); parseErr == nil {
			if loc := resolver.Resolve(ip); loc.CountryCode != "" {
				return loc.CountryCode
			}
		}
		if loc := resolver.ResolveRequest(r); loc.CountryCode != "" {
			return loc.CountryCode
		}
		if cfg.HTTP.TrustCFConnectingIP {
			raw := strings.ToUpper(strings.TrimSpace(r.Header.Get("CF-IPCountry")))
			if len(raw) == 2 && raw != "XX" && raw != "T1" {
				return raw
			}
		}
		return ""
	}, nil
}
