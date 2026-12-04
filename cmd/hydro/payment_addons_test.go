package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/notify"
	"github.com/hydrohq/hydrogo/modules/commerce"
	commercetransport "github.com/hydrohq/hydrogo/modules/commerce/transport"
)

type stubAddonProvider struct {
	method   string
	refunded []string
}

func (s *stubAddonProvider) StartPayment(_ context.Context, order commerce.Order, _ []commerce.OrderItem) (commerce.PaymentStart, error) {
	return commerce.PaymentStart{RedirectURL: "https://pay.example/" + order.ID, Method: s.method}, nil
}

func (s *stubAddonProvider) Refund(_ context.Context, order commerce.Order, _ commerce.PaymentCharge) error {
	s.refunded = append(s.refunded, order.ID)
	return nil
}

type stubAddonChecker struct {
	checked []string
}

func (s *stubAddonChecker) CheckPending(_ context.Context, orders []commerce.Order) {
	for _, o := range orders {
		s.checked = append(s.checked, o.ID)
	}
}

func TestPaymentAddonRegistrationAndRouting(t *testing.T) {
	paymentAddonsMu.Lock()
	orig := paymentAddons
	paymentAddons = nil
	paymentAddonsMu.Unlock()
	t.Cleanup(func() {
		paymentAddonsMu.Lock()
		paymentAddons = orig
		paymentAddonsMu.Unlock()
	})

	prov := &stubAddonProvider{method: "stripe"}
	checker := &stubAddonChecker{}

	registerPaymentAddon(paymentAddon{
		Name: "stripe",
		Enabled: func(modules map[string]bool, _ config.Config) bool {
			return modules["commerce"]
		},
		CSRFExemptPaths: func(modules map[string]bool, _ config.Config) []string {
			return []string{"/api/v1/payments/stripe/webhook"}
		},
		Build: func(_ *serveApp, _ commerce.Service, _ notify.Sender) (commerce.PaymentProvider, commerce.PendingPaymentChecker, []commercetransport.Route) {
			return prov, checker, []commercetransport.Route{
				{Pattern: "POST /api/v1/payments/stripe/webhook", Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				})},
			}
		},
	})

	app := &serveApp{modules: map[string]bool{"commerce": true}}

	if got := app.commercePaymentProviderName(); got != "stripe" {
		t.Fatalf("commercePaymentProviderName = %q, want stripe", got)
	}

	exempt := addonPaymentsCSRFExemptPaths(app.modules, app.cfg)
	if len(exempt) != 1 || exempt[0] != "/api/v1/payments/stripe/webhook" {
		t.Fatalf("unexpected CSRF exempt paths: %v", exempt)
	}

	p, routes := app.buildCommercePayments(commerce.Service{}, nil)
	if p == nil || len(routes) != 1 {
		t.Fatalf("expected provider and 1 route, got provider=%v routes=%d", p, len(routes))
	}

	lister, ok := p.(interface{ Names() []string })
	if !ok {
		t.Fatal("expected provider to implement Names() []string for checkout-config")
	}
	if names := lister.Names(); len(names) != 1 || names[0] != "stripe" {
		t.Fatalf("Names() = %v, want [stripe]", names)
	}

	start, err := p.StartPayment(commerce.WithPaymentMethod(context.Background(), "stripe"), commerce.Order{ID: "ord_1"}, nil)
	if err != nil || start.Method != "stripe" || start.RedirectURL != "https://pay.example/ord_1" {
		t.Fatalf("unexpected StartPayment result: %+v err=%v", start, err)
	}

	refunder, ok := p.(commerce.PaymentRefunder)
	if !ok {
		t.Fatal("expected provider to implement PaymentRefunder")
	}
	if err := refunder.Refund(context.Background(), commerce.Order{ID: "ord_1"}, commerce.PaymentCharge{Provider: "stripe"}); err != nil {
		t.Fatalf("Refund failed: %v", err)
	}
	if len(prov.refunded) != 1 || prov.refunded[0] != "ord_1" {
		t.Fatalf("expected ord_1 refunded, got %v", prov.refunded)
	}

	app.paymentCheckerMu.RLock()
	activeChecker := app.paymentChecker
	app.paymentCheckerMu.RUnlock()
	if activeChecker == nil {
		t.Fatal("expected paymentChecker to be wired")
	}
	activeChecker.CheckPending(context.Background(), []commerce.Order{{ID: "ord_pending", PaymentMethod: "stripe"}})
	if len(checker.checked) != 1 || checker.checked[0] != "ord_pending" {
		t.Fatalf("expected ord_pending checked, got %v", checker.checked)
	}
}
