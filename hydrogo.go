// Package hydrogo exposes the public Go extensibility SDK for HydroGo.
//
// Standard deployments run the prebuilt `hydro` binary with zero Go code.
// Projects that need custom synchronous validation, lifecycle hooks, HTTP
// endpoints, scheduled cron jobs, or workflow step handlers can import this
// package, register extensions against an *App (or the package DefaultApp via
// Register / RegisterPlugin), and build a single self-contained binary.
package hydrogo

import (
	"context"
	"strings"
	"sync"

	"github.com/hydrohq/hydrogo/internal/database"
)

// Plugin packages reusable hooks, routes, cron jobs, and workflow actions
// into a single unit that can be registered with RegisterPlugin.
type Plugin interface {
	Name() string
	Register(app *App)
}

type recordBeforeHook struct {
	collection string
	fn         func(context.Context, *RecordEvent) error
}

type recordAfterHook struct {
	collection string
	fn         func(context.Context, *RecordEvent)
}

// App holds registered lifecycle hooks, custom HTTP routes, scheduled cron
// jobs, and workflow actions for a HydroGo server instance.
type App struct {
	mu sync.RWMutex

	beforeMemberRegister []func(context.Context, *MemberRegisterEvent) error
	afterMemberRegister  []func(context.Context, *MemberRegisterEvent)

	beforeRecordCreate []recordBeforeHook
	afterRecordCreate  []recordAfterHook
	beforeRecordUpdate []recordBeforeHook
	afterRecordUpdate  []recordAfterHook
	afterRecordSaveTx  []recordBeforeHook
	beforeRecordDelete []recordBeforeHook
	afterRecordDelete  []recordAfterHook

	afterOrderPaid []func(context.Context, *OrderEvent)

	routes               []RouteSpec
	routePatterns        map[string]struct{}
	crons                []CronJob
	cronNames            map[string]struct{}
	workflowActions      map[string]WorkflowStepFunc
	adminExtensions      []AdminExtension
	adminExtIDs          map[string]struct{}
	sidebarProviders     []NamedAdminSidebarProvider
	sidebarProviderNames map[string]struct{}
	migrations           []database.RegisteredExtensionMigration
	migrationNS          map[string]struct{}
	plugins              map[string]struct{}
}

var defaultApp = New()

// New returns an isolated, empty App registry. Tests and multi-instance hosts
// should use New instead of DefaultApp to keep registrations isolated.
func New() *App {
	return &App{
		routePatterns:        make(map[string]struct{}),
		cronNames:            make(map[string]struct{}),
		workflowActions:      make(map[string]WorkflowStepFunc),
		adminExtIDs:          make(map[string]struct{}),
		sidebarProviderNames: make(map[string]struct{}),
		plugins:              make(map[string]struct{}),
	}
}

// DefaultApp returns the process-wide App used by init()-based plugins and the
// `hydro` CLI entrypoint.
func DefaultApp() *App {
	return defaultApp
}

// Register invokes fn on DefaultApp when fn is non-nil.
func Register(fn func(*App)) {
	if fn == nil {
		return
	}
	fn(defaultApp)
}

// RegisterPlugin registers plugin on DefaultApp. Registering the same non-empty
// plugin name more than once is a no-op.
func RegisterPlugin(plugin Plugin) {
	defaultApp.UsePlugin(plugin)
}

// UsePlugin registers plugin on a. Registering the same non-empty plugin name
// more than once is a no-op.
func (a *App) UsePlugin(plugin Plugin) {
	if a == nil || plugin == nil {
		return
	}
	name := strings.TrimSpace(plugin.Name())
	if name != "" {
		a.mu.Lock()
		if a.plugins == nil {
			a.plugins = make(map[string]struct{})
		}
		if _, exists := a.plugins[name]; exists {
			a.mu.Unlock()
			return
		}
		a.plugins[name] = struct{}{}
		a.mu.Unlock()
	}
	plugin.Register(a)
}
