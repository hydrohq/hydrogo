package main

import (
	"context"
	"sync"

	"github.com/hydrohq/hydrogo/internal/config"
)

// auditSinkAddon lets standalone enterprise observability extensions (such as
// OTLP, Datadog, or Splunk HEC audit exporters) register background export
// workers via init() without adding third-party SDKs to core.
type auditSinkAddon struct {
	Name    string
	Enabled func(modules map[string]bool, cfg config.Config) bool
	Start   func(ctx context.Context, a *serveApp)
}

var (
	auditSinkAddonsMu sync.RWMutex
	auditSinkAddons   []auditSinkAddon
)

func registerAuditSinkAddon(addon auditSinkAddon) {
	auditSinkAddonsMu.Lock()
	defer auditSinkAddonsMu.Unlock()
	auditSinkAddons = append(auditSinkAddons, addon)
}

func snapshotAuditSinkAddons() []auditSinkAddon {
	auditSinkAddonsMu.RLock()
	defer auditSinkAddonsMu.RUnlock()
	out := make([]auditSinkAddon, len(auditSinkAddons))
	copy(out, auditSinkAddons)
	return out
}

func (a *serveApp) startAuditSinkAddons(ctx context.Context) {
	for _, addon := range snapshotAuditSinkAddons() {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if addon.Start == nil {
			continue
		}
		startFn := addon.Start
		a.spawn(func() { startFn(ctx, a) })
	}
}
