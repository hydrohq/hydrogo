package commerce

import (
	"context"
	"errors"
	"strings"

	"github.com/hydrohq/hydrogo/internal/database"
)

// Shopper identifies whose cart a request touches: a logged-in member or an
// anonymous visitor's cookie token, never both.
type Shopper struct {
	MemberID       string
	AnonymousToken string
	Currency       string
}

// Cart operations for transport. Each runs in one transaction so the cart
// lookup, the change and the read-back see the same state (and, on
// PostgreSQL, the same tenant binding).

// CartFor returns the shopper's cart and its items, creating an empty cart
// on first use.
func (s Service) CartFor(ctx context.Context, shopper Shopper) (Cart, []CartItem, error) {
	var (
		cart  Cart
		items []CartItem
	)
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		if cart, err = s.GetOrCreateCart(ctx, tx, shopper.MemberID, shopper.AnonymousToken, shopper.Currency); err != nil {
			return err
		}
		items, err = s.Repository.ListItems(ctx, tx, cart.ID)
		return err
	})
	return cart, items, err
}

// AddToCart sets a line's quantity at the catalog price and returns the
// updated cart.
func (s Service) AddToCart(ctx context.Context, shopper Shopper, variantID string, quantity int) (Cart, []CartItem, error) {
	var (
		cart  Cart
		items []CartItem
	)
	// Priced before the transaction: the price source may read the database
	// itself, and with a one-connection pool (the compact profile) a lookup
	// inside the transaction waits forever for the connection it holds.
	if quantity <= 0 {
		return Cart{}, nil, errors.New("quantity must be positive")
	}
	unitPrice, err := s.unitPrice(ctx, variantID, shopper.Currency)
	if err != nil {
		return Cart{}, nil, err
	}
	err = s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		if cart, err = s.GetOrCreateCart(ctx, tx, shopper.MemberID, shopper.AnonymousToken, shopper.Currency); err != nil {
			return err
		}
		if err := s.addLine(ctx, tx, cart, variantID, quantity, unitPrice); err != nil {
			return err
		}
		items, err = s.Repository.ListItems(ctx, tx, cart.ID)
		return err
	})
	return cart, items, err
}

// RemoveFromCart deletes one line from the shopper's own cart.
func (s Service) RemoveFromCart(ctx context.Context, shopper Shopper, itemID string) (Cart, []CartItem, error) {
	var (
		cart  Cart
		items []CartItem
	)
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		if cart, err = s.GetOrCreateCart(ctx, tx, shopper.MemberID, shopper.AnonymousToken, shopper.Currency); err != nil {
			return err
		}
		if err := s.Repository.RemoveItem(ctx, tx, cart.ID, itemID); err != nil {
			return err
		}
		items, err = s.Repository.ListItems(ctx, tx, cart.ID)
		return err
	})
	return cart, items, err
}

// Stock returns a variant's stock row.
func (s Service) Stock(ctx context.Context, variantID string) (Stock, error) {
	var stock Stock
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		stock, err = s.Repository.GetStock(ctx, tx, variantID)
		return err
	})
	return stock, err
}

// StocksByVariantIDs returns stock rows for multiple variants.
func (s Service) StocksByVariantIDs(ctx context.Context, variantIDs []string) ([]Stock, error) {
	if len(variantIDs) == 0 {
		return []Stock{}, nil
	}
	var stocks []Stock
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		stocks, err = s.Repository.StocksByVariantIDs(ctx, tx, variantIDs)
		return err
	})
	return stocks, err
}

// SetStock sets a variant's available count (backwards-compatible wrapper over SetStockChecked).
func (s Service) SetStock(ctx context.Context, variantID string, available int) (Stock, error) {
	stock, _, _, err := s.SetStockChecked(ctx, SetStockInput{
		VariantID: variantID,
		Available: available,
	})
	return stock, err
}

// SetStockChecked sets available stock (with optional ExpectedAvailable CAS)
// and appends an immutable count ledger entry inside the same transaction.
func (s Service) SetStockChecked(ctx context.Context, input SetStockInput) (Stock, StockMovement, bool, error) {
	input.VariantID = strings.TrimSpace(input.VariantID)
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	if input.VariantID == "" || input.Available < 0 || len(input.IdempotencyKey) > 191 || len(strings.TrimSpace(input.Note)) > 500 {
		return Stock{}, StockMovement{}, false, ErrInvalidStockAdjustment
	}
	if input.ExpectedAvailable != nil && *input.ExpectedAvailable < 0 {
		return Stock{}, StockMovement{}, false, ErrInvalidStockAdjustment
	}

	var (
		stock     Stock
		movement  StockMovement
		duplicate bool
	)
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		stock, movement, duplicate, err = s.Repository.SetStockChecked(ctx, tx, input)
		return err
	})
	if err != nil && input.IdempotencyKey != "" && database.IsUniqueViolation(err) {
		return s.resolveDuplicateSetStock(ctx, input)
	}
	return stock, movement, duplicate, err
}

// AdjustStock applies an atomic relative (+N / -N) delta and writes an immutable movement row.
func (s Service) AdjustStock(ctx context.Context, input AdjustStockInput) (AdjustStockResult, error) {
	input.VariantID = strings.TrimSpace(input.VariantID)
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	if input.VariantID == "" || input.Delta == 0 || !ValidAdjustmentKind(input.Kind) || len(input.IdempotencyKey) > 191 || len(strings.TrimSpace(input.Note)) > 500 {
		return AdjustStockResult{}, ErrInvalidStockAdjustment
	}

	var result AdjustStockResult
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		stock, mov, dup, err := s.Repository.AdjustStock(ctx, tx, input)
		if err != nil {
			return err
		}
		result = AdjustStockResult{Stock: stock, Movement: mov, Duplicate: dup}
		return nil
	})
	if err != nil && input.IdempotencyKey != "" && database.IsUniqueViolation(err) {
		return s.resolveDuplicateAdjustStock(ctx, input)
	}
	return result, err
}

// ListStockMovements returns recent stock adjustment and count rows for a variant.
func (s Service) ListStockMovements(ctx context.Context, variantID string, limit, offset int) ([]StockMovement, error) {
	variantID = strings.TrimSpace(variantID)
	if variantID == "" {
		return []StockMovement{}, ErrInvalidStockAdjustment
	}
	var movements []StockMovement
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		movements, err = s.Repository.ListStockMovements(ctx, tx, variantID, limit, offset)
		return err
	})
	return movements, err
}

func (s Service) resolveDuplicateAdjustStock(ctx context.Context, input AdjustStockInput) (AdjustStockResult, error) {
	var result AdjustStockResult
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		existing, found, err := s.Repository.GetStockMovementByIdempotencyKey(ctx, tx, input.IdempotencyKey)
		if err != nil {
			return err
		}
		if !found {
			return ErrIdempotencyConflict
		}
		if existing.VariantID != input.VariantID || existing.Delta != input.Delta || existing.Kind != input.Kind {
			return ErrIdempotencyConflict
		}
		stock, err := s.Repository.GetStock(ctx, tx, input.VariantID)
		if err != nil {
			return err
		}
		result = AdjustStockResult{Stock: stock, Movement: existing, Duplicate: true}
		return nil
	})
	return result, err
}

func (s Service) resolveDuplicateSetStock(ctx context.Context, input SetStockInput) (Stock, StockMovement, bool, error) {
	var (
		stock    Stock
		existing StockMovement
	)
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var found bool
		var err error
		existing, found, err = s.Repository.GetStockMovementByIdempotencyKey(ctx, tx, input.IdempotencyKey)
		if err != nil {
			return err
		}
		if !found {
			return ErrIdempotencyConflict
		}
		if existing.VariantID != input.VariantID || existing.Kind != StockMovementCount || existing.AvailableAfter != input.Available {
			return ErrIdempotencyConflict
		}
		stock, err = s.Repository.GetStock(ctx, tx, input.VariantID)
		return err
	})
	return stock, existing, true, err
}

// CreateDiscountCode stores a new promo code (admin).
func (s Service) CreateDiscountCode(ctx context.Context, code DiscountCode) error {
	return s.Transactions.Within(ctx, func(tx database.Executor) error {
		return s.Repository.CreateDiscountCode(ctx, tx, code)
	})
}

func (s Service) ListDiscountCodes(ctx context.Context, limit, offset int) ([]DiscountCode, error) {
	var codes []DiscountCode
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		codes, err = s.Repository.ListDiscountCodes(ctx, tx, limit, offset)
		return err
	})
	return codes, err
}

// SetDiscountCodeActive switches a code on or off (codes are never deleted: orders reference them by code).
func (s Service) SetDiscountCodeActive(ctx context.Context, id string, active bool) (bool, error) {
	var found bool
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		found, err = s.Repository.SetDiscountCodeActive(ctx, tx, id, active)
		return err
	})
	return found, err
}

// LowStock lists variants with at most threshold sellable units left (the dashboard's restock warning).
func (s Service) LowStock(ctx context.Context, threshold, limit int) ([]Stock, error) {
	var stocks []Stock
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		var err error
		stocks, err = s.Repository.ListLowStock(ctx, tx, threshold, limit)
		return err
	})
	return stocks, err
}
