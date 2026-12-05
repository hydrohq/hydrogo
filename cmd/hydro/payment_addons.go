package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/notify"
	"github.com/hydrohq/hydrogo/modules/commerce"
	commercetransport "github.com/hydrohq/hydrogo/modules/commerce/transport"
)

// paymentAddon lets standalone payment gateway repositories (such as
// hydrohq/hydro-stripe) register themselves into cmd/hydro via init() without
// colliding with the hydromodules build tag or adding third-party SDKs to core.
type paymentAddon struct {
	Name            string
	Enabled         func(modules map[string]bool, cfg config.Config) bool
	CSRFExemptPaths func(modules map[string]bool, cfg config.Config) []string
	Build           func(a *serveApp, svc commerce.Service, notifier notify.Sender) (commerce.PaymentProvider, commerce.PendingPaymentChecker, []commercetransport.Route)
}

var (
	paymentAddonsMu sync.RWMutex
	paymentAddons   []paymentAddon
)

func registerPaymentAddon(addon paymentAddon) {
	paymentAddonsMu.Lock()
	defer paymentAddonsMu.Unlock()
	paymentAddons = append(paymentAddons, addon)
}

func snapshotPaymentAddons() []paymentAddon {
	paymentAddonsMu.RLock()
	defer paymentAddonsMu.RUnlock()
	out := make([]paymentAddon, len(paymentAddons))
	copy(out, paymentAddons)
	return out
}

func addonPaymentsCSRFExemptPaths(modules map[string]bool, cfg config.Config) []string {
	var paths []string
	for _, addon := range snapshotPaymentAddons() {
		if addon.Enabled != nil && !addon.Enabled(modules, cfg) {
			continue
		}
		if addon.CSRFExemptPaths != nil {
			paths = append(paths, addon.CSRFExemptPaths(modules, cfg)...)
		}
	}
	return paths
}

func (a *serveApp) addonPaymentMethodNames() []string {
	var names []string
	for _, addon := range snapshotPaymentAddons() {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if strings.TrimSpace(addon.Name) != "" {
			names = append(names, strings.TrimSpace(addon.Name))
		}
	}
	sort.Strings(names)
	return names
}

// buildCommercePayments composes both the optional hydromodules payments bundle
// and any standalone payment addons (e.g. hydro-stripe) into one provider,
// pending-payment checker, and route list.
func (a *serveApp) buildCommercePayments(svc commerce.Service, notifier notify.Sender) (commerce.PaymentProvider, []commercetransport.Route) {
	baseProvider, routes := a.buildPayments(svc, notifier)

	a.paymentCheckerMu.RLock()
	baseChecker := a.paymentChecker
	a.paymentCheckerMu.RUnlock()

	addons := snapshotPaymentAddons()
	addonProviders := make(map[string]commerce.PaymentProvider)
	addonCheckers := make(map[string]commerce.PendingPaymentChecker)
	var addonNames []string

	for _, addon := range addons {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if addon.Build == nil {
			continue
		}
		p, checker, extraRoutes := addon.Build(a, svc, notifier)
		if p != nil {
			addonProviders[addon.Name] = p
			addonNames = append(addonNames, addon.Name)
		}
		if checker != nil {
			addonCheckers[addon.Name] = checker
		}
		routes = append(routes, extraRoutes...)
	}

	if len(addonProviders) == 0 {
		return baseProvider, routes
	}

	sort.Strings(addonNames)

	// Always compose via compositePaymentProvider so Names() and Refund()
	// expose the active addon methods consistently to checkout-config.
	combined := compositePaymentProvider{
		base:         baseProvider,
		baseChecker:  baseChecker,
		addons:       addonProviders,
		addonChecker: addonCheckers,
		addonNames:   addonNames,
		defaultName:  addonNames[0],
	}
	if baseChecker != nil || len(addonCheckers) > 0 {
		a.paymentCheckerMu.Lock()
		a.paymentChecker = combined
		a.paymentCheckerMu.Unlock()
	}
	return combined, routes
}

type compositePaymentProvider struct {
	base         commerce.PaymentProvider
	baseChecker  commerce.PendingPaymentChecker
	addons       map[string]commerce.PaymentProvider
	addonChecker map[string]commerce.PendingPaymentChecker
	addonNames   []string
	defaultName  string
}

// Names returns all enabled payment method names (base + standalone addons)
// sorted and deduplicated so GET /api/v1/commerce/checkout-config advertises them.
func (c compositePaymentProvider) Names() []string {
	seen := make(map[string]bool)
	var out []string
	if lister, ok := c.base.(interface{ Names() []string }); ok {
		for _, n := range lister.Names() {
			if n != "" && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	for _, n := range c.addonNames {
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func (c compositePaymentProvider) StartPayment(ctx context.Context, order commerce.Order, items []commerce.OrderItem) (commerce.PaymentStart, error) {
	method := strings.TrimSpace(commerce.PaymentMethod(ctx))
	if method != "" {
		if p, ok := c.addons[method]; ok {
			start, err := p.StartPayment(ctx, order, items)
			if err == nil && start.Method == "" {
				start.Method = method
			}
			return start, err
		}
		if c.base != nil {
			return c.base.StartPayment(ctx, order, items)
		}
		return commerce.PaymentStart{}, fmt.Errorf("payments: method %q is not enabled", method)
	}
	if c.base != nil {
		return c.base.StartPayment(ctx, order, items)
	}
	p := c.addons[c.defaultName]
	start, err := p.StartPayment(ctx, order, items)
	if err == nil && start.Method == "" {
		start.Method = c.defaultName
	}
	return start, err
}

func (c compositePaymentProvider) Refund(ctx context.Context, order commerce.Order, charge commerce.PaymentCharge) error {
	if p, ok := c.addons[charge.Provider]; ok {
		refunder, ok := p.(commerce.PaymentRefunder)
		if !ok {
			return fmt.Errorf("payments: provider %q cannot refund", charge.Provider)
		}
		return refunder.Refund(ctx, order, charge)
	}
	if refunder, ok := c.base.(commerce.PaymentRefunder); ok {
		return refunder.Refund(ctx, order, charge)
	}
	return fmt.Errorf("payments: provider %q is not enabled for refunds", charge.Provider)
}

func (c compositePaymentProvider) CheckPending(ctx context.Context, orders []commerce.Order) {
	var baseOrders []commerce.Order
	addonBuckets := make(map[string][]commerce.Order)

	for _, o := range orders {
		if o.IsBankTransfer() {
			continue
		}
		if _, ok := c.addonChecker[o.PaymentMethod]; ok {
			addonBuckets[o.PaymentMethod] = append(addonBuckets[o.PaymentMethod], o)
			continue
		}
		baseOrders = append(baseOrders, o)
	}

	if c.baseChecker != nil && len(baseOrders) > 0 {
		c.baseChecker.CheckPending(ctx, baseOrders)
	}
	names := make([]string, 0, len(addonBuckets))
	for name := range addonBuckets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		c.addonChecker[name].CheckPending(ctx, addonBuckets[name])
	}
}
