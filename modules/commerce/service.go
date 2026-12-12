package commerce

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

// Repository is the subset of repository/sqlstore.Store the service needs,
// narrowed to an interface per modules/news's pattern so Service can be
// tested without a real database.
type Repository interface {
	EnsureStock(ctx context.Context, db database.Executor, variantID string, available int) error
	AdjustStock(ctx context.Context, db database.Executor, input AdjustStockInput) (Stock, StockMovement, bool, error)
	SetStockChecked(ctx context.Context, db database.Executor, input SetStockInput) (Stock, StockMovement, bool, error)
	GetStockMovementByIdempotencyKey(ctx context.Context, db database.Executor, key string) (StockMovement, bool, error)
	ListStockMovements(ctx context.Context, db database.Executor, variantID string, limit, offset int) ([]StockMovement, error)
	GetStock(ctx context.Context, db database.Executor, variantID string) (Stock, error)
	StocksByVariantIDs(ctx context.Context, db database.Executor, variantIDs []string) ([]Stock, error)
	ListLowStock(ctx context.Context, db database.Executor, threshold, limit int) ([]Stock, error)
	ReserveStock(ctx context.Context, db database.Executor, variantID string, quantity int) (bool, error)
	ReleaseReservation(ctx context.Context, db database.Executor, variantID string, quantity int) error
	CommitReservation(ctx context.Context, db database.Executor, variantID string, quantity int) error
	ReturnStock(ctx context.Context, db database.Executor, variantID string, quantity int) error

	CreateCart(ctx context.Context, db database.Executor, cart Cart) error
	GetCartByMember(ctx context.Context, db database.Executor, memberID string) (Cart, bool, error)
	GetCartByAnonymousToken(ctx context.Context, db database.Executor, token string) (Cart, bool, error)
	AddOrUpdateItem(ctx context.Context, db database.Executor, item CartItem) error
	RemoveItem(ctx context.Context, db database.Executor, cartID, itemID string) error
	ListItems(ctx context.Context, db database.Executor, cartID string) ([]CartItem, error)
	ClearCart(ctx context.Context, db database.Executor, cartID string) error

	CreateOrder(ctx context.Context, db database.Executor, order Order, items []OrderItem) (Order, bool, error)
	GetOrder(ctx context.Context, db database.Executor, id string) (Order, error)
	GetOrderByIdempotencyKey(ctx context.Context, db database.Executor, key string) (Order, bool, error)
	ListOrderItems(ctx context.Context, db database.Executor, orderID string) ([]OrderItem, error)
	ListPendingOrdersOlderThan(ctx context.Context, db database.Executor, cutoff time.Time, limit int) ([]Order, error)
	ListExpiredPendingOrders(ctx context.Context, db database.Executor, now, cardCutoff, bankTransferCutoff time.Time, limit int) ([]Order, error)
	UpdateOrderPaymentAttempt(ctx context.Context, db database.Executor, orderID, paymentMethod, paymentRef string) error
	ExtendOrderHold(ctx context.Context, db database.Executor, orderID string, holdUntil time.Time) error
	// ListOrders backs the admin order-browsing endpoint; either status
	// filter as "" skips it. See repository/sqlstore's own doc comment for
	// the pagination convention (limit+1 rows, no COUNT query).
	ListOrders(ctx context.Context, db database.Executor, paymentStatus PaymentStatus, fulfillmentStatus FulfillmentStatus, limit, offset int) ([]Order, error)
	UpdatePaymentStatus(ctx context.Context, db database.Executor, orderID string, from, to PaymentStatus) (bool, error)
	RecordPaymentNotification(ctx context.Context, db database.Executor, provider, eventID string) (bool, error)
	// RecordPaymentCharge stores the provider payment behind a paid order (a
	// repeat of the same provider payment is a no-op); LatestPaymentCharge
	// reads it back for a refund. ErrNoPaymentCharge when there is none.
	RecordPaymentCharge(ctx context.Context, db database.Executor, charge PaymentCharge) error
	LatestPaymentCharge(ctx context.Context, db database.Executor, orderID string) (PaymentCharge, error)
	// ListNotifiedOrdersNotPaid and StockReservationDrift back
	// Service.Reconcile -- a read-only consistency sweep, not part of the
	// checkout/payment path itself. See reconcile.go.
	ListNotifiedOrdersNotPaid(ctx context.Context, db database.Executor, provider string, limit int) ([]Order, error)
	StockReservationDrift(ctx context.Context, db database.Executor, limit int) ([]ReservationDrift, error)

	GetDiscountCodeByCode(ctx context.Context, db database.Executor, code string) (DiscountCode, error)
	RedeemDiscountCode(ctx context.Context, db database.Executor, id string, maxRedemptions int) (bool, error)
	// ReleaseDiscountCode undoes one redemption when an unpaid order is expired or cancelled.
	ReleaseDiscountCode(ctx context.Context, db database.Executor, code string) error
	// CreateDiscountCode is not called by Checkout; it is here only so the
	// admin transport handler can reach it through the same narrow
	// interface setStock already uses for EnsureStock.
	CreateDiscountCode(ctx context.Context, db database.Executor, code DiscountCode) error
	ListDiscountCodes(ctx context.Context, db database.Executor, limit, offset int) ([]DiscountCode, error)
	SetDiscountCodeActive(ctx context.Context, db database.Executor, id string, active bool) (bool, error)

	// ClaimShipment, ReleaseShipmentClaim and RecordShipment are
	// Service.CreateShipment's three guarded steps: claim a paid,
	// unfulfilled order (unfulfilled -> preparing) before calling the
	// carrier, give the claim back if the carrier refuses, and record the
	// tracking details (preparing -> shipped). A claim older than
	// staleBefore can be taken again, so a crash mid-call does not strand
	// the order.
	ClaimShipment(ctx context.Context, db database.Executor, orderID string, staleBefore time.Time) (bool, error)
	ReleaseShipmentClaim(ctx context.Context, db database.Executor, orderID string) error
	RecordShipment(ctx context.Context, db database.Executor, orderID string, shipment ShipmentResult, shippedAt time.Time) (bool, error)
	GetOrderByShipmentID(ctx context.Context, db database.Executor, shipmentID string) (Order, error)
	UpdateShipmentTracking(ctx context.Context, db database.Executor, orderID, trackingNumber, trackingURL, labelURL string) error
	CancelShipmentRecord(ctx context.Context, db database.Executor, orderID string) (bool, error)
	MarkOrderDelivered(ctx context.Context, db database.Executor, orderID string, deliveredAt time.Time) (bool, error)

	RecordRefundRequired(ctx context.Context, db database.Executor, item RefundRequired) error
	CountUnresolvedRefundRequired(ctx context.Context, db database.Executor) (int, error)
	ListRefundRequired(ctx context.Context, db database.Executor, unresolvedOnly bool, limit, offset int) ([]RefundRequired, error)
	ResolveRefundRequired(ctx context.Context, db database.Executor, id, note string, resolvedAt time.Time) (bool, error)
	RecordSMSDedup(ctx context.Context, db database.Executor, dedupKey, orderID, phone, event string, sentAt time.Time) (bool, error)

	ClaimInvoice(ctx context.Context, db database.Executor, orderID, provider string, claimedAt, staleBefore time.Time) (bool, error)
	RecordInvoiceIssued(ctx context.Context, db database.Executor, orderID string, result InvoiceResult, invoicedAt time.Time) (bool, error)
	RecordInvoiceFailed(ctx context.Context, db database.Executor, orderID, errMsg string, failedAt time.Time) (bool, error)
	ListOrdersDueForAutoInvoice(ctx context.Context, db database.Executor, paidBefore time.Time, limit int) ([]Order, error)
}

// OutboxWriter is the subset of internal/outbox/sqlstore.Store the service
// needs to publish order lifecycle events, narrowed per modules/news's
// OutboxWriter pattern so Service stays testable without a real outbox.
type OutboxWriter interface {
	Enqueue(ctx context.Context, tx database.Executor, id, topic, aggregateID string, payloadVersion int) error
}

type Service struct {
	Transactions database.Transactor
	Repository   Repository
	// CartTTL is how long an idle cart (and its stock reservations made at
	// checkout) lives before worker.go reclaims it. Defaults to 30 minutes.
	CartTTL time.Duration
	// Outbox is optional; when set, Checkout and ConfirmPayment publish
	// order.created/order.paid for cmd/hydro's webhook delivery. Nil is a
	// valid, fully functional configuration -- an inactive commerce module
	// adds no events, and a project with no configured webhooks need not
	// pay for enqueuing them.
	Outbox OutboxWriter
	// Pricing is operator-set tax/shipping configuration, applied to every
	// checkout; see PricingConfig's own doc comment. The zero value adds
	// no tax and no shipping, exactly reproducing the total-is-just-the-
	// subtotal behaviour this module had before Pricing existed.
	Pricing PricingConfig
	// PricingResolver optionally overrides Pricing per request (for example from
	// operator-editable site_settings). When nil, Service.Pricing is used as-is.
	PricingResolver func(ctx context.Context) PricingConfig
	// Prices is the authoritative unit price for every cart line; see
	// PriceSource. Checkout fails with ErrNoPriceSource when it is nil.
	Prices PriceSource
	// InvoiceCustomers is optional: when set, invoicing resolves buyer
	// TCKN/VKN/tax office records saved alongside an order.
	InvoiceCustomers InvoiceCustomerResolver
	// DiscountRequiresMember refuses a discount code on a guest checkout (a code is a member benefit).
	DiscountRequiresMember bool
	// AfterOrderPaid is invoked after an order transitions to paid and commits.
	AfterOrderPaid func(ctx context.Context, order Order)
}

// EffectivePricing returns the active pricing configuration for ctx,
// falling back to the static Pricing field when no resolver is wired.
func (s Service) EffectivePricing(ctx context.Context) PricingConfig {
	if s.PricingResolver != nil {
		return s.PricingResolver(ctx)
	}
	return s.Pricing
}

// emit enqueues one order lifecycle event, deterministically keyed so a
// retried caller (Checkout's idempotent retry, ConfirmPayment's redelivered
// webhook) can never enqueue the same event twice -- the outbox's own
// dedup, matching modules/news/service.go's events() helper.
func (s Service) emit(ctx context.Context, db database.Executor, topic, aggregateID string) error {
	if s.Outbox == nil {
		return nil
	}
	return s.Outbox.Enqueue(ctx, db, "commerce-outbox-"+topic+"-"+aggregateID, topic, aggregateID, 1)
}

// emitRepeatable queues an outbox event that may legitimately occur more than
// once for the same aggregate (e.g. a replacement shipment after cancellation).
func (s Service) emitRepeatable(ctx context.Context, db database.Executor, topic, aggregateID string) error {
	if s.Outbox == nil {
		return nil
	}
	id, err := newID("commerce-outbox-" + topic + "-")
	if err != nil {
		return err
	}
	return s.Outbox.Enqueue(ctx, db, id, topic, aggregateID, 1)
}

func (s Service) cartTTL() time.Duration {
	if s.CartTTL <= 0 {
		return 30 * time.Minute
	}
	return s.CartTTL
}

func newID(prefix string) (string, error) {
	raw := make([]byte, 15)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(raw), nil
}

// GetOrCreateCart returns the caller's existing cart (by member id or
// anonymous token -- exactly one must be set) or creates a new, empty one.
func (s Service) GetOrCreateCart(ctx context.Context, db database.Executor, memberID, anonymousToken, currency string) (Cart, error) {
	if (memberID == "") == (anonymousToken == "") {
		return Cart{}, ErrInvalidCart
	}
	var (
		cart  Cart
		found bool
		err   error
	)
	if memberID != "" {
		cart, found, err = s.Repository.GetCartByMember(ctx, db, memberID)
	} else {
		cart, found, err = s.Repository.GetCartByAnonymousToken(ctx, db, anonymousToken)
	}
	if err != nil {
		return Cart{}, err
	}
	if found {
		return cart, nil
	}
	id, err := newID("cart_")
	if err != nil {
		return Cart{}, err
	}
	now := time.Now().UTC()
	cart = Cart{ID: id, MemberID: memberID, AnonymousToken: anonymousToken, Currency: currency, CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(s.cartTTL())}
	if err := s.Repository.CreateCart(ctx, db, cart); err != nil {
		return Cart{}, err
	}
	return cart, nil
}

// AddItem adds or updates a line item's desired quantity, priced from
// Service.Prices (never from the caller). Stock is not reserved here --
// only at Checkout. The stored price is for display; Checkout prices every
// line again, so a price change between add and pay is honoured.
//
// Do not call AddItem inside a transaction when Prices reads the database:
// with a one-connection pool the lookup waits for the connection the
// transaction holds. AddToCart prices first, then opens its transaction.
func (s Service) AddItem(ctx context.Context, db database.Executor, cart Cart, variantID string, quantity int) error {
	if quantity <= 0 {
		return errors.New("quantity must be positive")
	}
	unitPrice, err := s.unitPrice(ctx, variantID, cart.Currency)
	if err != nil {
		return err
	}
	return s.addLine(ctx, db, cart, variantID, quantity, unitPrice)
}

func (s Service) addLine(ctx context.Context, db database.Executor, cart Cart, variantID string, quantity int, unitPrice int64) error {
	id, err := newID("item_")
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	item := CartItem{ID: id, CartID: cart.ID, VariantID: variantID, Quantity: quantity, UnitPriceCents: unitPrice, CreatedAt: now, UpdatedAt: now}
	return s.Repository.AddOrUpdateItem(ctx, db, item)
}

// RecordRefundRequired saves a manual refund requirement row in a transaction.
// If the item has no ID, one with the "rrq_" prefix is generated.
func (s Service) RecordRefundRequired(ctx context.Context, item RefundRequired) error {
	if s.Repository == nil {
		return ErrRepositoryRequired
	}
	return s.Transactions.Within(ctx, func(tx database.Executor) error {
		if item.ID == "" {
			var err error
			item.ID, err = newID("rrq_")
			if err != nil {
				return err
			}
		}
		if item.CreatedAt.IsZero() {
			item.CreatedAt = time.Now().UTC()
		}
		return s.Repository.RecordRefundRequired(ctx, tx, item)
	})
}

// CountUnresolvedRefundRequired returns the number of unresolved refund_required items.
func (s Service) CountUnresolvedRefundRequired(ctx context.Context) (int, error) {
	if s.Repository == nil {
		return 0, ErrRepositoryRequired
	}
	var count int
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		count, err = s.Repository.CountUnresolvedRefundRequired(ctx, tx)
		return err
	})
	return count, err
}

// ListRefundsRequired queries recorded manual refund requirements.
func (s Service) ListRefundsRequired(ctx context.Context, unresolvedOnly bool, limit, offset int) ([]RefundRequired, error) {
	if s.Repository == nil {
		return nil, ErrRepositoryRequired
	}
	var results []RefundRequired
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		results, err = s.Repository.ListRefundRequired(ctx, tx, unresolvedOnly, limit, offset)
		return err
	})
	return results, err
}

// ResolveRefundRequired marks a manual refund as resolved with a note.
func (s Service) ResolveRefundRequired(ctx context.Context, id, note string) (bool, error) {
	if s.Repository == nil {
		return false, ErrRepositoryRequired
	}
	var resolved bool
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		resolved, err = s.Repository.ResolveRefundRequired(ctx, tx, id, note, time.Now().UTC())
		return err
	})
	return resolved, err
}

// RecordSMSDedup records a customer SMS dedup key atomically in the database.
// Returns false if the SMS was already recorded for this key (duplicate).
func (s Service) RecordSMSDedup(ctx context.Context, dedupKey, orderID, phone, event string) (bool, error) {
	if s.Repository == nil {
		return false, ErrRepositoryRequired
	}
	var inserted bool
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		inserted, err = s.Repository.RecordSMSDedup(ctx, tx, dedupKey, orderID, phone, event, time.Now().UTC())
		return err
	})
	return inserted, err
}
