package main

import (
	"sync"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

// invoiceAddon lets standalone invoicing repositories (such as Xero or
// QuickBooks) register themselves via init() without colliding with
// hydromodules' configuredInvoiceProvider().
type invoiceAddon struct {
	Name    string
	Enabled func(modules map[string]bool, cfg config.Config) bool
	Build   func(a *serveApp) commerce.InvoiceProvider
}

var (
	invoiceAddonsMu sync.RWMutex
	invoiceAddons   []invoiceAddon
)

func registerInvoiceAddon(addon invoiceAddon) {
	invoiceAddonsMu.Lock()
	defer invoiceAddonsMu.Unlock()
	invoiceAddons = append(invoiceAddons, addon)
}

func (a *serveApp) addonInvoiceProvider() commerce.InvoiceProvider {
	invoiceAddonsMu.RLock()
	addons := append([]invoiceAddon(nil), invoiceAddons...)
	invoiceAddonsMu.RUnlock()

	for _, addon := range addons {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if addon.Build == nil {
			continue
		}
		if p := addon.Build(a); p != nil {
			return p
		}
	}
	return nil
}
