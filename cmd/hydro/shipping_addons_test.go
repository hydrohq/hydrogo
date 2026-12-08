package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/modules/commerce"
	commercetransport "github.com/hydrohq/hydrogo/modules/commerce/transport"
)

type stubShippingAddonProvider struct {
	name      string
	created   []string
	cancelled []string
}

func (s *stubShippingAddonProvider) Name() string { return s.name }

func (s *stubShippingAddonProvider) CreateShipment(_ context.Context, order commerce.Order, _ []commerce.OrderItem) (commerce.ShipmentResult, error) {
	s.created = append(s.created, order.ID)
	return commerce.ShipmentResult{Carrier: s.name, TrackingNumber: "TRK-" + order.ID}, nil
}

func (s *stubShippingAddonProvider) CancelOrderShipment(_ context.Context, order commerce.Order) error {
	s.cancelled = append(s.cancelled, order.ID)
	return nil
}

func TestShippingAddonRegistrationAndComposition(t *testing.T) {
	shippingAddonsMu.Lock()
	orig := shippingAddons
	shippingAddons = nil
	shippingAddonsMu.Unlock()
	t.Cleanup(func() {
		shippingAddonsMu.Lock()
		shippingAddons = orig
		shippingAddonsMu.Unlock()
	})

	shippo := &stubShippingAddonProvider{name: "shippo"}
	easypost := &stubShippingAddonProvider{name: "easypost"}

	registerShippingAddon(shippingAddon{
		Name: "shippo",
		Enabled: func(modules map[string]bool, _ config.Config) bool {
			return modules["commerce"]
		},
		CSRFExemptPaths: func(map[string]bool, config.Config) []string {
			return []string{"/api/v1/commerce/shipping/shippo/webhook"}
		},
		Build: func(_ *serveApp, _ commerce.Service, _ func(*http.Request) string) (commerce.ShippingProvider, []commercetransport.Route) {
			return shippo, []commercetransport.Route{
				{Pattern: "POST /api/v1/commerce/shipping/shippo/webhook", Handler: http.NotFoundHandler()},
			}
		},
	})
	registerShippingAddon(shippingAddon{
		Name: "easypost",
		Enabled: func(modules map[string]bool, _ config.Config) bool {
			return modules["commerce"]
		},
		Build: func(_ *serveApp, _ commerce.Service, _ func(*http.Request) string) (commerce.ShippingProvider, []commercetransport.Route) {
			return easypost, nil
		},
	})

	app := &serveApp{modules: map[string]bool{"commerce": true}}
	exempt := addonShippingCSRFExemptPaths(app.modules, app.cfg)
	if len(exempt) != 1 || exempt[0] != "/api/v1/commerce/shipping/shippo/webhook" {
		t.Fatalf("unexpected CSRF exempt paths: %v", exempt)
	}

	prov, routes := app.buildCommerceShipping(commerce.Service{}, nil)
	if prov == nil || len(routes) != 1 {
		t.Fatalf("expected composed shipping provider and 1 route, got prov=%v routes=%d", prov, len(routes))
	}

	inspector, ok := prov.(commerce.CarrierInspector)
	if !ok {
		t.Fatal("expected composite shipping provider to implement CarrierInspector")
	}
	infos := inspector.CarrierInfos()
	if len(infos) != 2 || infos[0].Key != "easypost" || infos[1].Key != "shippo" {
		t.Fatalf("unexpected carrier infos: %+v", infos)
	}

	ctx := commerce.WithShipmentInput(context.Background(), commerce.ShipmentInput{Carrier: "shippo"})
	res, err := prov.CreateShipment(ctx, commerce.Order{ID: "ord_9"}, nil)
	if err != nil || res.Carrier != "shippo" || res.TrackingNumber != "TRK-ord_9" {
		t.Fatalf("CreateShipment = %+v err=%v", res, err)
	}

	canceller, ok := prov.(commerce.ShipmentOrderCanceller)
	if !ok {
		t.Fatal("expected composite shipping provider to implement ShipmentOrderCanceller")
	}
	if err := canceller.CancelOrderShipment(context.Background(), commerce.Order{ID: "ord_9", ShippingCarrier: "shippo"}); err != nil {
		t.Fatalf("CancelOrderShipment error = %v", err)
	}
	if len(shippo.cancelled) != 1 || shippo.cancelled[0] != "ord_9" {
		t.Fatalf("expected shippo cancel, got %v", shippo.cancelled)
	}
}
