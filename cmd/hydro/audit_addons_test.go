package main

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
)

func TestAuditSinkAddonStart(t *testing.T) {
	auditSinkAddonsMu.Lock()
	orig := auditSinkAddons
	auditSinkAddons = nil
	auditSinkAddonsMu.Unlock()
	t.Cleanup(func() {
		auditSinkAddonsMu.Lock()
		auditSinkAddons = orig
		auditSinkAddonsMu.Unlock()
	})

	var started atomic.Int32
	registerAuditSinkAddon(auditSinkAddon{
		Name: "siem",
		Enabled: func(_ map[string]bool, cfg config.Config) bool {
			return hasLicenseFeature(cfg, "enterprise_sso")
		},
		Start: func(_ context.Context, _ *serveApp) {
			started.Add(1)
		},
	})

	app := &serveApp{
		cfg: config.Config{License: config.License{Required: true, Features: []string{"enterprise_sso"}}},
	}
	app.startAuditSinkAddons(context.Background())
	app.workers.Wait()
	if started.Load() != 1 {
		t.Fatalf("started = %d, want 1", started.Load())
	}
}
