package commerce

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

// newOrderNumber generates a short, human-readable order number (YYMMDD-XXXX)
// while Order.ID remains the 120-bit unguessable token for guest URL security.
func newOrderNumber(now time.Time) string {
	n, err := rand.Int(rand.Reader, big.NewInt(9000))
	if err != nil {
		return fmt.Sprintf("%s-%04d", now.Format("060102"), now.UnixNano()%9000+1000)
	}
	return fmt.Sprintf("%s-%04d", now.Format("060102"), n.Int64()+1000)
}

// CheckoutRequest carries what Checkout needs beyond the cart itself.
type CheckoutRequest struct {
	CartID          string
	MemberID        string
	GuestName       string
	GuestEmail      string
	GuestPhone      string
	GuestAddress    string
	GuestCity       string
	GuestDistrict   string
	GuestCountry    string
	GuestPostalCode string
	IdempotencyKey  string
	// Currency is the cart's currency (the store's configured default).
	// Empty falls back to TRY for callers that predate this field.
	Currency string
	// ItemTitles/SKUs let the caller supply catalog data (from the
	// content-type record) for each cart item, keyed by variant id -- the
	// service has no direct access to content-type records. They are
	// display text only; prices always come from Service.Prices.
	ItemTitles map[string]string
	ItemSKUs   map[string]string
	// DiscountCode is optional; an invalid, expired, exhausted or
	// below-minimum code returns ErrDiscountCodeInvalid rather than
	// silently checking out at full price.
	DiscountCode string
	// PaymentMethod is the method the shopper chose; a configured method
	// discount applies when no discount code was given.
	PaymentMethod   string
	MaxLineQuantity int
}

var (
	// ErrDiscountCodeInvalid wraps every reason a code does not apply, so
	// transport can tell "this code is bad" apart from other failures.
	ErrDiscountMemberRequired = errors.New("discount codes are for signed-in members")
	ErrDiscountCodeInvalid    = errors.New("discount code cannot be applied to this order")
	// ErrIdempotencyConflict means the idempotency key already belongs to
	// another cart's order. The other order is never returned.
	ErrIdempotencyConflict = errors.New("idempotency key was already used for a different checkout")
	// ErrEmptyCart means there is nothing to check out.
	ErrEmptyCart            = errors.New("cart is empty")
	ErrLineQuantityExceeded = errors.New("cart line quantity exceeds the configured maximum")
)

// idempotencyHash binds an idempotency key to the cart that used it, so a
// key cannot be replayed from another cart to read someone else's order.
func idempotencyHash(req CheckoutRequest) string {
	sum := sha256.Sum256([]byte(req.CartID + "\x00" + req.MemberID + "\x00" + req.IdempotencyKey))
	return hex.EncodeToString(sum[:])
}

func (r CheckoutRequest) currency() string {
	if strings.TrimSpace(r.Currency) == "" {
		return "TRY"
	}
	return strings.TrimSpace(r.Currency)
}

// Checkout is PlaceOrder without the created flag, for callers that do not
// run side effects.
func (s Service) Checkout(ctx context.Context, req CheckoutRequest) (Order, error) {
	order, _, err := s.PlaceOrder(ctx, req)
	return order, err
}

// PlaceOrder reserves stock for every item in the cart and creates the
// order in one transaction: if any item can't be reserved, nothing is
// reserved and no order exists. Every line is priced from Service.Prices.
// created is false when the idempotency key matched an order this same cart
// already placed; callers must then skip side effects (e-mails, payment
// start) they already ran the first time.
func (s Service) PlaceOrder(ctx context.Context, req CheckoutRequest) (Order, bool, error) {
	if req.IdempotencyKey == "" {
		return Order{}, false, errors.New("checkout requires an idempotency key")
	}
	if s.DiscountRequiresMember && strings.TrimSpace(req.DiscountCode) != "" && req.MemberID == "" {
		return Order{}, false, ErrDiscountMemberRequired
	}
	hash := idempotencyHash(req)
	currency := req.currency()
	prices, err := s.priceCart(ctx, req.CartID, currency)
	if err != nil {
		return Order{}, false, err
	}
	pricing := s.EffectivePricing(ctx)
	var (
		result  Order
		created bool
	)
	err = s.Transactions.Within(ctx, func(tx database.Executor) error {
		// A retry returns the original order without re-validating: the
		// discount code would otherwise see its own redemption as
		// "exhausted" and fail a retry that should just succeed again.
		if existing, found, err := s.Repository.GetOrderByIdempotencyKey(ctx, tx, req.IdempotencyKey); err != nil {
			return err
		} else if found {
			if existing.IdempotencyHash != hash {
				return ErrIdempotencyConflict
			}
			result = existing
			return nil
		}

		items, err := s.Repository.ListItems(ctx, tx, req.CartID)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return ErrEmptyCart
		}
		maxQuantity := req.MaxLineQuantity
		if maxQuantity <= 0 {
			maxQuantity = 100
		}

		orderID, err := newID("order_")
		if err != nil {
			return err
		}
		now := time.Now().UTC()

		// Verify every item is priced and aggregate quantities per variant.
		variantQuantities := make(map[string]int)
		for _, item := range items {
			if _, ok := prices[item.VariantID]; !ok {
				// Added after the prices were read; never charge an unpriced line.
				return ErrCartChanged
			}
			variantQuantities[item.VariantID] += item.Quantity
			if item.Quantity <= 0 || item.Quantity > maxQuantity || variantQuantities[item.VariantID] > maxQuantity {
				return ErrLineQuantityExceeded
			}
		}

		// Sort variant IDs deterministically to establish a consistent lock order and prevent deadlocks.
		variantIDs := make([]string, 0, len(variantQuantities))
		for vID := range variantQuantities {
			variantIDs = append(variantIDs, vID)
		}
		sort.Strings(variantIDs)

		// Reserve stock in deterministic variant ID order with merged quantities.
		for _, vID := range variantIDs {
			ok, err := s.Repository.ReserveStock(ctx, tx, vID, variantQuantities[vID])
			if err != nil {
				return err
			}
			if !ok {
				return ErrOutOfStock
			}
		}

		var subtotal int64
		orderItems := make([]OrderItem, 0, len(items))
		orderSKUs := make([]string, 0, len(items))
		for _, item := range items {
			unitPrice := prices[item.VariantID]
			lineTotal, ok := checkedMulInt64(unitPrice, int64(item.Quantity))
			if !ok {
				return errors.New("order line total overflows int64")
			}
			subtotal, ok = checkedAddInt64(subtotal, lineTotal)
			if !ok {
				return errors.New("order subtotal overflows int64")
			}
			itemID, err := newID("oi_")
			if err != nil {
				return err
			}
			itemSKU := req.ItemSKUs[item.VariantID]
			orderSKUs = append(orderSKUs, itemSKU)
			orderItems = append(orderItems, OrderItem{
				ID: itemID, OrderID: orderID, VariantID: item.VariantID,
				SKU: itemSKU, Title: req.ItemTitles[item.VariantID],
				Quantity: item.Quantity, UnitPriceCents: unitPrice, TotalCents: lineTotal,
			})
		}

		discountCode, discountCents, err := s.resolveDiscount(ctx, tx, req.DiscountCode, subtotal, now)
		if err != nil {
			return err
		}
		methodMarker := ""
		if discountCode == nil && discountCents == 0 {
			if methodDiscount := pricing.methodDiscount(req.PaymentMethod, subtotal); methodDiscount > 0 {
				discountCents = methodDiscount
				methodMarker = MethodDiscountPrefix + req.PaymentMethod
			}
		}
		breakdown := pricing.PriceWithSKUs(subtotal, discountCents, orderSKUs)

		order := Order{
			ID: orderID, OrderNumber: newOrderNumber(now), MemberID: req.MemberID,
			GuestName: req.GuestName, GuestEmail: req.GuestEmail, GuestPhone: req.GuestPhone,
			GuestAddress: req.GuestAddress, GuestCity: req.GuestCity, GuestDistrict: req.GuestDistrict, GuestCountry: req.GuestCountry, GuestPostalCode: req.GuestPostalCode,
			IdempotencyKey: req.IdempotencyKey, IdempotencyHash: hash, Currency: currency,
			SubtotalCents: breakdown.SubtotalCents, DiscountCents: breakdown.DiscountCents, TaxCents: breakdown.TaxCents, ShippingCents: breakdown.ShippingCents, TotalCents: breakdown.TotalCents,
			PaymentMethod: strings.TrimSpace(req.PaymentMethod),
			PaymentStatus: PaymentPending, FulfillmentStatus: FulfillmentUnfulfilled,
			CreatedAt: now, UpdatedAt: now,
		}
		if discountCode != nil {
			order.DiscountCode = discountCode.Code
		} else if methodMarker != "" {
			order.DiscountCode = methodMarker
		}
		stored, isNew, err := s.Repository.CreateOrder(ctx, tx, order, orderItems)
		if err != nil {
			return err
		}
		if !isNew {
			// Lost a race with a concurrent request carrying the same key:
			// returning the error rolls back this attempt's reservations.
			if stored.IdempotencyHash != hash {
				return ErrIdempotencyConflict
			}
			result = stored
			return errRetryLostRace
		}
		if discountCode != nil {
			applied, err := s.Repository.RedeemDiscountCode(ctx, tx, discountCode.ID, discountCode.MaxRedemptions)
			if err != nil {
				return err
			}
			if !applied {
				// Another checkout took the last redemption between the
				// read above and this guarded UPDATE.
				return ErrDiscountCodeInvalid
			}
		}
		if claimer, ok := s.Repository.(interface {
			ClaimCart(context.Context, database.Executor, string) (int64, error)
		}); ok {
			claimed, err := claimer.ClaimCart(ctx, tx, req.CartID)
			if err != nil {
				return err
			}
			if claimed == 0 {
				return ErrEmptyCart
			}
		} else if err := s.Repository.ClearCart(ctx, tx, req.CartID); err != nil {
			return err
		}
		if stored.TotalCents == 0 {
			paid, err := s.Repository.UpdatePaymentStatus(ctx, tx, stored.ID, PaymentPending, PaymentPaid)
			if err != nil {
				return err
			}
			if !paid {
				return ErrOrderNotPayable
			}
			for _, item := range orderItems {
				if err := s.Repository.CommitReservation(ctx, tx, item.VariantID, item.Quantity); err != nil {
					return err
				}
			}
			stored.PaymentStatus = PaymentPaid
			if err := s.emit(ctx, tx, "order.paid", stored.ID); err != nil {
				return err
			}
		}
		if err := s.emit(ctx, tx, "order.created", stored.ID); err != nil {
			return err
		}
		result, created = stored, true
		return nil
	})
	if errors.Is(err, errRetryLostRace) {
		return result, false, nil
	}
	if err != nil {
		return Order{}, false, err
	}
	if created && result.PaymentStatus == PaymentPaid && s.AfterOrderPaid != nil {
		s.AfterOrderPaid(ctx, result)
	}
	return result, created, nil
}

// ErrCartChanged means an item was added while the checkout was pricing the
// cart. Retrying prices the new contents.
var ErrCartChanged = errors.New("the cart changed during checkout")

// priceCart reads the cart in a short transaction, then prices each variant
// outside any transaction (the price source may need its own connection).
func (s Service) priceCart(ctx context.Context, cartID, currency string) (map[string]int64, error) {
	var items []CartItem
	if err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		items, err = s.Repository.ListItems(ctx, tx, cartID)
		return err
	}); err != nil {
		return nil, err
	}
	prices := make(map[string]int64, len(items))
	for _, item := range items {
		if _, done := prices[item.VariantID]; done {
			continue
		}
		price, err := s.unitPrice(ctx, item.VariantID, currency)
		if err != nil {
			return nil, err
		}
		prices[item.VariantID] = price
	}
	return prices, nil
}

// errRetryLostRace rolls back a checkout that lost the idempotency race;
// the winner's order is returned to the caller instead of an error.
var errRetryLostRace = errors.New("checkout lost the idempotency race")

func (s Service) resolveDiscount(ctx context.Context, tx database.Executor, code string, subtotal int64, now time.Time) (*DiscountCode, int64, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	if normalized == "" {
		return nil, 0, nil
	}
	discount, err := s.Repository.GetDiscountCodeByCode(ctx, tx, normalized)
	if err != nil {
		if errors.Is(err, ErrDiscountCodeNotFound) {
			return nil, 0, ErrDiscountCodeInvalid
		}
		return nil, 0, err
	}
	cents, err := discount.DiscountFor(subtotal, now)
	if err != nil {
		return nil, 0, ErrDiscountCodeInvalid
	}
	return &discount, cents, nil
}
