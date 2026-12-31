package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/adminstudio"
	aicore "github.com/hydrohq/hydrogo/internal/ai"
	"github.com/hydrohq/hydrogo/internal/analytics"
	analyticsstore "github.com/hydrohq/hydrogo/internal/analytics/sqlstore"
	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/auth"
	authstore "github.com/hydrohq/hydrogo/internal/auth/sqlstore"
	"github.com/hydrohq/hydrogo/internal/blueprints"
	"github.com/hydrohq/hydrogo/internal/cache"
	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/linkcheck"
	"github.com/hydrohq/hydrogo/internal/mailer"
	mailstore "github.com/hydrohq/hydrogo/internal/mailer/sqlstore"
	"github.com/hydrohq/hydrogo/internal/media"
	"github.com/hydrohq/hydrogo/internal/observability"
	pushservice "github.com/hydrohq/hydrogo/internal/push"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/search"
	"github.com/hydrohq/hydrogo/internal/security"
	securitystore "github.com/hydrohq/hydrogo/internal/security/sqlstore"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/storefront"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/updater"
	"github.com/hydrohq/hydrogo/internal/webhooks"
	"github.com/hydrohq/hydrogo/internal/workflows"
	workflowstore "github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
	"github.com/hydrohq/hydrogo/modules/commerce"
	"github.com/hydrohq/hydrogo/modules/members"
	memberstore "github.com/hydrohq/hydrogo/modules/members/sqlstore"
	membertransport "github.com/hydrohq/hydrogo/modules/members/transport"
	newsservice "github.com/hydrohq/hydrogo/modules/news"
	newsstore "github.com/hydrohq/hydrogo/modules/news/repository/sqlstore"
	newstransport "github.com/hydrohq/hydrogo/modules/news/transport"
	pagesstore "github.com/hydrohq/hydrogo/modules/pages/repository/sqlstore"
	pageservice "github.com/hydrohq/hydrogo/modules/pages/service"
	pagetransport "github.com/hydrohq/hydrogo/modules/pages/transport"
	"github.com/hydrohq/hydrogo/modules/seo"
	"github.com/hydrohq/hydrogo/modules/site"
	sitestore "github.com/hydrohq/hydrogo/modules/site/repository/sqlstore"
	sitetransport "github.com/hydrohq/hydrogo/modules/site/transport"
)

// serveApp carries the dependencies serve() wires together: configuration,
// the database, stores, services and module handlers. The init* methods fill
// it in a fixed order (see serve), the route methods read it, and close
// releases resources in reverse order of acquisition.
type serveApp struct {
	// paymentChecker is set when the payment methods are built (route setup) and read by the
	// background worker that settles orders paid without the shopper coming back.
	paymentCheckerMu sync.RWMutex
	paymentChecker   commerce.PendingPaymentChecker

	ctx       context.Context
	stop      context.CancelFunc
	startedAt time.Time
	stderr    io.Writer
	opts      serveOptions
	cfg       config.Config
	devMode   bool
	closers   []func() error
	// workers tracks every background goroutine startWorkers launches, so
	// Serve can wait for them to actually exit after the HTTP server stops
	// instead of only cancelling their context and returning immediately --
	// a scheduled backup's VACUUM INTO mid-flight would otherwise be cut off
	// with a partial file left behind.
	workers sync.WaitGroup

	restartMu         sync.Mutex
	restartExecutable string

	updateCacheMu     sync.Mutex
	updateCacheStatus updater.UpdateStatus
	updateCacheAt     time.Time
	updateCacheKey    string

	tenantResolver      *tenant.HostResolver
	tenantGovernor      *tenant.Governor
	tenantScopes        []tenant.Scope
	requireTenantScope  bool
	memoryStore         *cache.MemoryStore
	negativeDomainCache *cache.Cache[bool]
	modules             map[string]bool

	// Database and security core.
	budget        capacity.Budget
	db            *sql.DB
	transactioner database.Transactor
	ipBlocklist   *security.IPBlocklist
	banStore      securitystore.BanStore
	redisClient   redisRuntime

	// Accounts.
	userStore       *authstore.UserStore
	userAdmin       auth.UserAdminRepository
	roleStore       auth.RoleStore
	sessionStore    *authstore.SessionStore
	authSvc         *auth.AuthService
	mfaService      *auth.MFAService
	recoveryService *auth.PasswordRecovery
	auditRecorder   auth.AuditRecorder
	authHTTP        auth.HTTPHandler
	mobileAuthHTTP  auth.MobileHTTPHandler
	memberStore     memberstore.Store
	memberSessions  expiredSessionCleaner
	memberService   members.Service
	memberHTTP      membertransport.Handler
	memberOAuthHTTP *membertransport.OAuthHandler
	smtpSender      mailer.Sender

	// AI metering shared for the lifetime of the process.
	aiLedgerOnce sync.Once
	aiLedger     *aicore.MemoryLedger

	// Optional modules.
	contentAssistant aicore.Assistant
	contentAIAudit   auditstore.Store
	pushDispatcher   *pushservice.Dispatcher
	realtimeHub      *realtime.Hub
	editPresence     *realtime.Presence
	analyticsStore   analyticsstore.Store
	contentViewQueue *analytics.ContentViewQueue
	searchQueryQueue *analytics.SearchQueryQueue
	noCookieQueue    *analytics.NoCookieQueue
	noCookieHasher   *analytics.VisitorHasher

	// Content.
	publicPageCache  pageCache
	publicNewsCache  newsCache
	publicHTMLCache  *server.PublicHTMLCache
	staticCacheDir   string
	contentService   pageservice.ContentService
	mediaService     media.Service
	mediaHTTP        media.HTTPHandler
	pageStore        pagesstore.Store
	siteStore        sitestore.Store
	newsRouteStore   newsstore.Store
	spoolStore       mailstore.Spool
	mailWorker       mailer.SpoolWorker
	siteService      site.Service
	siteHTTP         sitetransport.Handler
	linkScanManager  *linkcheck.Manager
	linkScanOrigin   string
	redirectRegistry *site.RedirectRegistry
	newsService      newsservice.Service
	newsWorker       newsservice.Worker
	studioRegistry   adminstudio.Registry
	// contentTypes are the loaded YAML content types and contentLocales the
	// site locales they are served in; both feed the admin schema.
	stateMu            sync.RWMutex
	collectionService  collections.Service
	searchDriver       search.IndexDriver
	contentTypes       []contenttypes.Definition
	tenantContentTypes map[string][]contenttypes.Definition
	copilotLogs        map[string][]aicore.CopilotActionLog
	contentLocales     contenttypes.Locales
	pageHTTP           pagetransport.Handler
	pageLLMSCache      *seo.DiscoveryCache
	newsHTTP           newstransport.Handler
	externalStorefront *storefront.ExternalStorefront

	// Runtime.
	metrics          *observability.Metrics
	hookOnce         sync.Once
	hookStatus       *hookStatus
	hookCall         contenttypes.HookCaller
	webhookEndpoints []webhooks.Endpoint
	setupState       *adminSetupState
	setupURL         string
	logger           *slog.Logger
	extApp           *hydrogo.App
	workflowDefs     []workflows.Definition
	workflowStore    workflowstore.Store
	workflowEngine   *workflows.Engine
	// actionIdempotency remembers declarative action results across requests.
	actionIdempotency contenttypes.ActionIdempotency
	dashboards        []config.DashboardConfig
}

// getAILedger returns the process-lifetime AI usage ledger shared by copilot calls.
func (a *serveApp) getAILedger() *aicore.MemoryLedger {
	a.aiLedgerOnce.Do(func() {
		if a.aiLedger == nil {
			a.aiLedger = &aicore.MemoryLedger{}
		}
	})
	return a.aiLedger
}

// onClose registers a cleanup step; close runs them last-in, first-out, like
// the defers they replace.
func (a *serveApp) onClose(fn func() error) {
	a.closers = append(a.closers, fn)
}

func (a *serveApp) close() error {
	var err error
	for i := len(a.closers) - 1; i >= 0; i-- {
		if closeErr := a.closers[i](); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}
	a.closers = nil
	return err
}

func (a *serveApp) getMemoryStore() *cache.MemoryStore {
	if a.memoryStore == nil {
		a.memoryStore = cache.NewMemoryStore(cache.MemoryStoreOptions{
			MaxEntries:      10000,
			JanitorInterval: time.Minute,
		})
		a.onClose(a.memoryStore.Close)
	}
	return a.memoryStore
}

// newRateLimiter returns a Redis-backed limiter when Redis is configured and
// an in-memory MemoryStore limiter otherwise, tenant-scoped when tenancy is on.
func (a *serveApp) newRateLimiter(limit int, window time.Duration) security.RateLimiter {
	return newRuntimeRateLimiter(a.redisClient, a.getMemoryStore(), a.cfg.Redis.KeyPrefix, limit, window, a.requireTenantScope)
}

// activeStudioCollections lists the admin studio collections of enabled modules.
func (a *serveApp) activeStudioCollections() []adminstudio.Collection {
	return adminstudio.FilterActiveCollections(a.studioRegistry.Collections(), a.modules)
}

// spawn runs fn in a goroutine tracked by a.workers, so Serve can wait for
// every background worker to actually exit after the HTTP server stops.
// Panics are recovered and logged so a single faulty worker cannot tear down
// the HTTP server without a graceful drain.
func (a *serveApp) spawn(fn func()) {
	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer func() {
			if rec := recover(); rec != nil {
				if a.logger != nil {
					a.logger.Error("background worker panicked", "panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
				} else if a.stderr != nil {
					_, _ = fmt.Fprintf(a.stderr, "hydro background worker panicked: %v\n%s\n", rec, debug.Stack())
				}
			}
		}()
		fn()
	}()
}

// getContentTypes returns a thread-safe snapshot of global content types.
func (a *serveApp) getContentTypes() []contenttypes.Definition {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	out := make([]contenttypes.Definition, len(a.contentTypes))
	copy(out, a.contentTypes)
	return out
}

// contentTypesForContext returns the merged content types visible to ctx. When
// tenancy is active and ctx carries a tenant scope, tenant-specific schemas
// override or extend the global definitions without leaking across tenants.
func (a *serveApp) contentTypesForContext(ctx context.Context) []contenttypes.Definition {
	a.stateMu.RLock()
	base := make([]contenttypes.Definition, len(a.contentTypes))
	copy(base, a.contentTypes)
	if !a.requireTenantScope || ctx == nil {
		a.stateMu.RUnlock()
		return base
	}
	scope, err := tenant.FromContext(ctx)
	if err != nil || scope.TenantID == "" {
		a.stateMu.RUnlock()
		return base
	}
	tenantDefs, loaded := a.tenantContentTypes[scope.TenantID]
	a.stateMu.RUnlock()

	if !loaded {
		tDir := a.contentTypesDirForContext(ctx)
		if info, statErr := os.Stat(tDir); statErr == nil && info.IsDir() {
			if diskDefs, loadErr := contenttypes.LoadDir(tDir); loadErr == nil {
				a.stateMu.Lock()
				if a.tenantContentTypes == nil {
					a.tenantContentTypes = make(map[string][]contenttypes.Definition)
				}
				if existing, ok := a.tenantContentTypes[scope.TenantID]; ok {
					tenantDefs = existing
				} else {
					tenantDefs = diskDefs
					a.tenantContentTypes[scope.TenantID] = diskDefs
				}
				a.stateMu.Unlock()
			}
		}
	}
	if len(tenantDefs) == 0 {
		return base
	}
	return mergeContentTypeDefinitions(base, tenantDefs)
}

func mergeContentTypeDefinitions(base, overrides []contenttypes.Definition) []contenttypes.Definition {
	merged := make([]contenttypes.Definition, 0, len(base)+len(overrides))
	indexByID := make(map[string]int, len(base)+len(overrides))
	for _, def := range base {
		if idx, exists := indexByID[def.ID]; exists {
			merged[idx] = def
			continue
		}
		indexByID[def.ID] = len(merged)
		merged = append(merged, def)
	}
	for _, def := range overrides {
		if idx, exists := indexByID[def.ID]; exists {
			merged[idx] = def
			continue
		}
		indexByID[def.ID] = len(merged)
		merged = append(merged, def)
	}
	return merged
}

// hydrateTenantBlueprint loads a tenant's blueprint definitions (disk preset
// directory if present, otherwise built-in archetype definitions) merged with
// any tenant-specific YAML overrides into a.tenantContentTypes.
func (a *serveApp) hydrateTenantBlueprint(scope tenant.Scope, blueprint string) {
	if scope.TenantID == "" {
		return
	}
	baseDir := a.cfg.ContentTypesDir
	if baseDir == "" {
		baseDir = "content-types"
	}
	bp := strings.ToLower(strings.TrimSpace(blueprint))
	var defs []contenttypes.Definition
	if bp != "" && bp != "blank" {
		if bpDefs, err := contenttypes.LoadDir(filepath.Join(baseDir, bp)); err == nil && len(bpDefs) > 0 {
			defs = bpDefs
		} else {
			defs = blueprints.ArchetypeDefinitions(bp)
		}
	}
	tDir := filepath.Join(baseDir, "tenants", scope.TenantID)
	if info, statErr := os.Stat(tDir); statErr == nil && info.IsDir() {
		if tDefs, err := contenttypes.LoadDir(tDir); err == nil && len(tDefs) > 0 {
			defs = mergeContentTypeDefinitions(defs, tDefs)
		}
	}
	if len(defs) == 0 {
		return
	}
	a.stateMu.Lock()
	if a.tenantContentTypes == nil {
		a.tenantContentTypes = make(map[string][]contenttypes.Definition)
	}
	a.tenantContentTypes[scope.TenantID] = defs
	a.stateMu.Unlock()
}

// getTenantScopes returns a thread-safe snapshot of registered tenant scopes.
func (a *serveApp) getTenantScopes() []tenant.Scope {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	out := make([]tenant.Scope, len(a.tenantScopes))
	copy(out, a.tenantScopes)
	return out
}

// registerTenantScope registers a new tenant scope and optional host mapping at
// runtime and synchronizes active collection schemas without restarting the server.
func (a *serveApp) registerTenantScope(ctx context.Context, host string, scope tenant.Scope) error {
	a.stateMu.Lock()
	exists := false
	for _, existing := range a.tenantScopes {
		if existing.TenantID == scope.TenantID {
			exists = true
			break
		}
	}
	if !exists {
		a.tenantScopes = append(a.tenantScopes, scope)
	}
	a.stateMu.Unlock()

	if a.tenantResolver != nil && host != "" {
		a.tenantResolver.SetHost(host, scope)
	}

	if a.collectionService.Repository != nil {
		scopedCtx := tenant.WithScope(ctx, scope)
		defs := a.contentTypesForContext(scopedCtx)
		if len(defs) > 0 {
			schemas, err := contenttypes.Schemas(defs)
			if err != nil {
				return err
			}
			if err := a.collectionService.SyncSchemas(scopedCtx, schemas); err != nil {
				return err
			}
		}
	}
	return nil
}
