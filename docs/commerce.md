# Commerce

The `commerce` module adds a cart, guest/member checkout, order lifecycle,
payment and shipping provider plumbing, tax/discounts and operator tooling
on top of a catalog that lives in ordinary content types. It is opt-in: add
`commerce` to `modules:` in your config (or start from `hydro new --preset
commerce`).

## Catalog

Products, variants and categories are content types, not module code --
`content-types/commerce/{categories,products,variants,product_images}.yaml`.
They get the normal content-type treatment: admin screens, search/filter,
and a public read API at `/api/v1/content/{categories,products,variants}`.
Stock, pricing at checkout time, carts and orders are the commerce module's
own SQL tables; see `docs/decisions/0012-commerce-catalog-as-content-types.md`
for why the split sits there.

## Public API

| Route | Notes |
|---|---|
| `GET /api/v1/commerce/cart` | The caller's cart (member session or anonymous cart cookie). |
| `POST /api/v1/commerce/cart/items` | Add a line item; price is always looked up server-side from the catalog, a client-sent price is ignored. |
| `PATCH /api/v1/commerce/cart/items/{id}` | Update a cart line item quantity. |
| `DELETE /api/v1/commerce/cart/items/{id}` | Remove a line item. |
| `POST /api/v1/commerce/cart/discount` | Apply a discount code to the caller's cart. |
| `DELETE /api/v1/commerce/cart/discount` | Remove the applied discount code from the cart. |
| `GET /api/v1/commerce/stock/{variantID}` | Current available/reserved stock for one variant. |
| `GET /api/v1/commerce/currencies` | Configured default/display currencies and rates (presentation only). |
| `GET /api/v1/commerce/checkout-config` | What checkout needs from the client: tax rate/inclusivity, shipping fee/threshold, enabled payment providers. |
| `POST /api/v1/commerce/checkout` | Places the order from the current cart. Idempotent per `(member or anonymous cart, idempotency_key)` -- a retried request with the same key returns the same order instead of creating a second one. |
| `GET /api/v1/commerce/orders` | List orders belonging to the signed-in member. |
| `GET /api/v1/commerce/orders/{id}` | One order (its own cart/member only). |
| `POST /api/v1/commerce/orders/{id}/payment` | Starts a payment with the configured provider (if any) and returns its redirect/token. |
| `GET /api/v1/commerce/feed.xml` | Merchant product catalog feed (XML). |

All public routes are rate-limited; writes go through the same CSRF/session
rules as the rest of the API.

## Admin API

Requires `admin.commerce.read` or `admin.commerce.write` (checked through
the shared permission middleware, like every other admin route):

| Route | Permission |
|---|---|
| `GET /api/v1/admin/commerce/orders` | read |
| `GET /api/v1/admin/commerce/orders/{id}` | read |
| `POST /api/v1/admin/commerce/orders/{id}/refund` | write |
| `POST /api/v1/admin/commerce/orders/{id}/resolve-refund` | write |
| `POST /api/v1/admin/commerce/orders/{id}/invoice` | write |
| `GET /api/v1/admin/commerce/stock` | read |
| `GET /api/v1/admin/commerce/stock/low` | read |
| `GET /api/v1/admin/commerce/stock/movements` | read |
| `POST /api/v1/admin/commerce/stock` | write |
| `GET /api/v1/admin/commerce/discount-codes` | read |
| `POST /api/v1/admin/commerce/discount-codes` | write |
| `DELETE /api/v1/admin/commerce/discount-codes/{code}` | write |
| `POST /api/v1/admin/commerce/orders/{id}/shipment` | write |

The admin Orders screen (`/admin/commerce`, shown only when the `commerce`
module is on) lists orders with a payment-status filter and search, and a
detail view with customer, address, line items, pricing breakdown and a
"hand to carrier" action for paid, unshipped orders.

## CLI

```bash
hydro commerce reconcile [--provider NAME] [--hold 30m] [--stale-after 15m] [--limit 100] [--json]
```

A read-only consistency sweep for stale pending orders, a payment
notification that arrived but never flipped the order's status, and
stock-reservation drift. The same sweep also runs in the background every
five minutes and logs a warning when a report is not clean. See
`docs/decisions/0018-commerce-reconciliation.md`.

## Payments

Payment gateways are optional add-on modules distributed separately; the core
only defines the `commerce.PaymentProvider` interface (see below) and works
without any gateway. The shopper's choice travels as `payment_method` on
`POST /api/v1/commerce/checkout` (and on `POST .../orders/{id}/payment` to
retry or switch); the response's `payment` carries `method` plus either a
`redirect_url`/`token` or manual transfer `instructions` (account, reference,
amount). Gateway-specific routes (callbacks, webhooks) are added by the
module that implements the gateway.

| Route | Notes |
|---|---|
| `POST /api/v1/admin/commerce/orders/{id}/confirm-transfer` | Operator marks a manual bank transfer as received (`admin.commerce.write`); available when a transfer method is provided by an add-on |

## Provider Interfaces & Decoupled Architecture

In accordance with core architectural guidelines (no customer-specific or domestic courier/gateway implementations in core binary), payment and shipping carriers are decoupled into clean Go interfaces:

### `PaymentProvider`
```go
type PaymentProvider interface {
    StartPayment(ctx context.Context, order Order, items []OrderItem) (PaymentStart, error)
}
```
Extended lifecycles (authorize, capture, refund) can optionally implement `AdvancedPaymentProvider`.

### `ShippingProvider`
```go
type ShippingProvider interface {
    Name() string
    CreateShipment(ctx context.Context, order Order, items []OrderItem) (ShipmentResult, error)
}
```
Carriers supporting tracking and cancellation can optionally implement `CarrierAdapter`.

### Registering External Payment Add-ons (`paymentAddon`)

Standalone payment repositories (without colliding with `-tags hydromodules`) register themselves into `cmd/hydro` via `registerPaymentAddon` inside a file guarded by their own build tag (for example `//go:build hydrostripe`):

```go
//go:build hydrostripe

package main

func init() {
    server.AllowDuringMaintenance(stripe.WebhookPath)
    registerPaymentAddon(paymentAddon{
        Name: "stripe",
        Enabled: func(modules map[string]bool, cfg config.Config) bool {
            return modules["commerce"] && stripe.FromConfig(cfg).Enabled()
        },
        CSRFExemptPaths: func(modules map[string]bool, cfg config.Config) []string {
            return []string{stripe.WebhookPath}
        },
        Build: func(a *serveApp, svc commerce.Service, notifier notify.Sender) (commerce.PaymentProvider, commerce.PendingPaymentChecker, []commercetransport.Route) {
            // Return your PaymentProvider (implement PaymentRefunder too for admin refunds),
            // PendingPaymentChecker (for lost-webhook recovery), and public webhook routes.
            ...
        },
    })
}
```

### Official Open-Source Stripe Module (`hydrohq/hydro-stripe`)

HydroGo ships an official, zero-external-SDK Stripe integration in [`hydrohq/hydro-stripe`](https://github.com/hydrohq/hydro-stripe) (MIT licensed):

```bash
git clone https://github.com/hydrohq/hydrogo.git
git clone https://github.com/hydrohq/hydro-stripe.git

bash hydro-stripe/apply.sh ./hydrogo --build
# Or combine with commercial modules:
# bash hydro-modules/apply.sh ./hydrogo && go build -tags hydromodules,hydrostripe -o bin/hydro ./cmd/hydro
```

Configure via `config.yaml` or environment variables:

```yaml
modules:
  commerce: true

stripe:
  secret_key: ""        # Prefer HYDRO_STRIPE_SECRET_KEY in env
  webhook_secret: ""    # Prefer HYDRO_STRIPE_WEBHOOK_SECRET
  success_url: "https://yourstore.com/checkout/success"
  cancel_url: "https://yourstore.com/checkout/cancel"
```

Verify locally or in CI:
- `GET /api/v1/commerce/checkout-config` includes `"stripe"` in `payment_methods`.
- `stripe listen --forward-to http://127.0.0.1:8080/api/v1/payments/stripe/webhook` forwards signed events during local testing.
- `go test -v -tags hydrostripe ./modules/payments/stripe/... ./cmd/hydro/...` runs unit + full SQLite end-to-end checkout→webhook→refund→reconcile tests.
- `hydro doctor --config config.yaml` and `hydro commerce reconcile --json` verify production readiness and webhook consistency.

Shipping and invoicing extensions can still be registered via `registeredShippingProvider` / `RegisterShippingProvider` and `RegisterInvoiceProvider`.

## Configuration

See the `commerce:` section of `config.example.yaml` for optional keys (tax, shipping fees, currencies) and `notifications.telegram` for order/reconciliation alerts. Everything under `commerce:` is optional -- with it empty, cart and checkout still work with no payment provider, no carrier, no tax, no shipping fee and TRY/USD/EUR as the configured currency.

## Storefront

Core ships no storefront. Build one in any framework against this API (catalog, cart, guest and member checkout, order confirmation, member login/account/order history) and either deploy it separately or let HydroGo proxy it with `storefront.external.enabled` and `storefront.external.upstream` (`HYDRO_STOREFRONT_EXTERNAL_ENABLED`, `HYDRO_STOREFRONT_EXTERNAL_UPSTREAM`). See [deployment.md](deployment.md#storefront-in-front-of-hydro-lessons-from-a-real-launch) for routing a separate storefront on the same domain.
