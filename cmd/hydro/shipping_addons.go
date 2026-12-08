package main

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/modules/commerce"
	commercetransport "github.com/hydrohq/hydrogo/modules/commerce/transport"
)

// shippingAddon lets standalone shipping carrier repositories (such as
// global Shippo/EasyPost modules) register themselves into cmd/hydro via
// init() without colliding with the hydromodules build tag or adding
// third-party SDKs to core.
type shippingAddon struct {
	Name            string
	Enabled         func(modules map[string]bool, cfg config.Config) bool
	CSRFExemptPaths func(modules map[string]bool, cfg config.Config) []string
	Build           func(a *serveApp, svc commerce.Service, clientIP func(*http.Request) string) (commerce.ShippingProvider, []commercetransport.Route)
}

var (
	shippingAddonsMu sync.RWMutex
	shippingAddons   []shippingAddon
)

func registerShippingAddon(addon shippingAddon) {
	shippingAddonsMu.Lock()
	defer shippingAddonsMu.Unlock()
	shippingAddons = append(shippingAddons, addon)
}

func snapshotShippingAddons() []shippingAddon {
	shippingAddonsMu.RLock()
	defer shippingAddonsMu.RUnlock()
	out := make([]shippingAddon, len(shippingAddons))
	copy(out, shippingAddons)
	return out
}

func addonShippingCSRFExemptPaths(modules map[string]bool, cfg config.Config) []string {
	var paths []string
	for _, addon := range snapshotShippingAddons() {
		if addon.Enabled != nil && !addon.Enabled(modules, cfg) {
			continue
		}
		if addon.CSRFExemptPaths != nil {
			paths = append(paths, addon.CSRFExemptPaths(modules, cfg)...)
		}
	}
	return paths
}

func (a *serveApp) buildCommerceShipping(svc commerce.Service, clientIP func(*http.Request) string) (commerce.ShippingProvider, []commercetransport.Route) {
	baseProvider := a.buildCarriers()
	routes := a.shippingRoutes(svc, clientIP)

	addons := snapshotShippingAddons()
	addonProviders := make(map[string]commerce.ShippingProvider)
	var addonNames []string

	for _, addon := range addons {
		if addon.Enabled != nil && !addon.Enabled(a.modules, a.cfg) {
			continue
		}
		if addon.Build == nil {
			continue
		}
		p, extraRoutes := addon.Build(a, svc, clientIP)
		if p != nil {
			name := strings.TrimSpace(addon.Name)
			if name == "" {
				name = strings.TrimSpace(p.Name())
			}
			if name != "" {
				addonProviders[name] = p
				addonNames = append(addonNames, name)
			}
		}
		routes = append(routes, extraRoutes...)
	}

	if len(addonProviders) == 0 {
		return baseProvider, routes
	}
	if baseProvider == nil && len(addonNames) == 1 {
		return addonProviders[addonNames[0]], routes
	}

	sort.Strings(addonNames)
	return compositeShippingProvider{
		base:        baseProvider,
		addons:      addonProviders,
		addonNames:  addonNames,
		defaultName: addonNames[0],
	}, routes
}

type compositeShippingProvider struct {
	base        commerce.ShippingProvider
	addons      map[string]commerce.ShippingProvider
	addonNames  []string
	defaultName string
}

func (c compositeShippingProvider) Name() string {
	if c.base != nil {
		return c.base.Name()
	}
	return c.defaultName
}

func (c compositeShippingProvider) DefaultCarrier() string {
	if inspector, ok := c.base.(commerce.CarrierInspector); ok && inspector.DefaultCarrier() != "" {
		return inspector.DefaultCarrier()
	}
	return c.Name()
}

func (c compositeShippingProvider) CarrierInfos() []commerce.CarrierInfo {
	seen := make(map[string]bool)
	var infos []commerce.CarrierInfo
	if inspector, ok := c.base.(commerce.CarrierInspector); ok {
		for _, info := range inspector.CarrierInfos() {
			if info.Key != "" && !seen[info.Key] {
				seen[info.Key] = true
				infos = append(infos, info)
			}
		}
	} else if c.base != nil && c.base.Name() != "" {
		seen[c.base.Name()] = true
		_, supportsOffers := c.base.(commerce.ShipmentOfferer)
		_, supportsCancel := c.base.(commerce.ShipmentOrderCanceller)
		infos = append(infos, commerce.CarrierInfo{Key: c.base.Name(), SupportsOffers: supportsOffers, SupportsCancel: supportsCancel})
	}
	for _, name := range c.addonNames {
		if seen[name] {
			continue
		}
		seen[name] = true
		p := c.addons[name]
		_, supportsOffers := p.(commerce.ShipmentOfferer)
		_, supportsCancel := p.(commerce.ShipmentOrderCanceller)
		infos = append(infos, commerce.CarrierInfo{Key: name, SupportsOffers: supportsOffers, SupportsCancel: supportsCancel})
	}
	return infos
}

func (c compositeShippingProvider) selectProvider(carrier string) (commerce.ShippingProvider, bool) {
	carrier = strings.ToLower(strings.TrimSpace(carrier))
	if carrier != "" {
		if p, ok := c.addons[carrier]; ok {
			return p, true
		}
		if c.base != nil {
			return c.base, true
		}
		return nil, false
	}
	if c.base != nil {
		return c.base, true
	}
	p, ok := c.addons[c.defaultName]
	return p, ok
}

func (c compositeShippingProvider) CreateShipment(ctx context.Context, order commerce.Order, items []commerce.OrderItem) (commerce.ShipmentResult, error) {
	in := commerce.ShipmentInputFrom(ctx)
	p, ok := c.selectProvider(in.Carrier)
	if !ok || p == nil {
		return commerce.ShipmentResult{}, errors.New("shipping: no carrier configured")
	}
	return p.CreateShipment(ctx, order, items)
}

func (c compositeShippingProvider) ListShipmentOffers(ctx context.Context, order commerce.Order, items []commerce.OrderItem) (commerce.ShipmentOfferDraft, error) {
	in := commerce.ShipmentInputFrom(ctx)
	p, ok := c.selectProvider(in.Carrier)
	if !ok || p == nil {
		return commerce.ShipmentOfferDraft{}, errors.New("shipping: no carrier configured")
	}
	offerer, ok := p.(commerce.ShipmentOfferer)
	if !ok {
		return commerce.ShipmentOfferDraft{}, errors.New("shipping: carrier does not support shipment offers")
	}
	return offerer.ListShipmentOffers(ctx, order, items)
}

func (c compositeShippingProvider) CancelOrderShipment(ctx context.Context, order commerce.Order) error {
	p, ok := c.selectProvider(order.ShippingCarrier)
	if !ok || p == nil {
		return errors.New("shipping: no carrier configured")
	}
	canceller, ok := p.(commerce.ShipmentOrderCanceller)
	if !ok {
		return errors.New("shipping: carrier does not support shipment cancellation")
	}
	return canceller.CancelOrderShipment(ctx, order)
}
