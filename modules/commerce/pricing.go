package commerce

import (
	"math"
	"strings"
)

// PricingConfig is operator-set, not per-order: cmd/hydro builds one from
// config.Commerce and gives every Service the same values. The zero value
// (TaxRate 0, no shipping) reproduces Phase 2's original behaviour exactly
// -- total is just the subtotal -- so a project that sets none of this up
// is unaffected.
type PricingConfig struct {
	// TaxRate is the KDV/VAT rate, e.g. 0.20 for 20%. Zero disables tax.
	TaxRate float64
	// TaxInclusive means catalog prices already include tax: TaxCents on
	// the resulting breakdown is then informational only (backed out of
	// the price for display/reporting), not added on top of it. False
	// means catalog prices are pre-tax and TaxCents is added to the total.
	TaxInclusive bool
	// ShippingFlatRateCents is a single flat shipping fee. Zero disables
	// shipping entirely (a project not ready to model shipping yet is
	// unaffected).
	ShippingFlatRateCents int64
	// ShippingFreeAboveCents waives ShippingFlatRateCents once the
	// pre-discount subtotal reaches it. Zero means no free-shipping
	// threshold (shipping, if configured, always applies).
	ShippingFreeAboveCents int64
	// ShippingFreeSKUPrefixes waives ShippingFlatRateCents when any line
	// item's SKU begins with one of these prefixes (case-insensitive).
	ShippingFreeSKUPrefixes []string
	// MethodDiscountPercent maps a payment method to a percentage taken off
	// the subtotal when the shopper chooses it at checkout (for example a
	// bank-transfer discount). It never combines with a discount code, and
	// the order records it as MethodDiscountPrefix + method so a payment
	// provider can refuse to start a different method on that order.
	MethodDiscountPercent map[string]float64
}

// MethodDiscountPrefix marks Order.DiscountCode as a payment-method discount.
const MethodDiscountPrefix = "method:"

// methodDiscount returns the discount for method on subtotalCents, or 0.
func (p PricingConfig) methodDiscount(method string, subtotalCents int64) int64 {
	percent := p.MethodDiscountPercent[method]
	if percent <= 0 || percent > 100 {
		return 0
	}
	return int64(math.Round(float64(subtotalCents) * percent / 100))
}

// PricingBreakdown is what Checkout stores on the order and what the
// storefront shows as a subtotal/discount/tax/shipping/total receipt.
type PricingBreakdown struct {
	SubtotalCents int64
	DiscountCents int64
	TaxCents      int64
	ShippingCents int64
	TotalCents    int64
}

// Price computes a full breakdown from a cart's subtotal and an
// already-validated discount amount (Service.resolveDiscount computes
// that part; Price only applies it). Discount is applied before tax, the
// ordinary rule business tax law expects, and can never push the taxable
// base below zero.
func (p PricingConfig) Price(subtotalCents, discountCents int64) PricingBreakdown {
	return p.PriceWithSKUs(subtotalCents, discountCents, nil)
}

func checkedMulInt64(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if a > 0 && b > 0 && a > math.MaxInt64/b {
		return 0, false
	}
	if a > 0 && b < 0 && b < math.MinInt64/a {
		return 0, false
	}
	if a < 0 && b > 0 && a < math.MinInt64/b {
		return 0, false
	}
	if a < 0 && b < 0 && a < math.MaxInt64/b {
		return 0, false
	}
	return a * b, true
}

func checkedAddInt64(a, b int64) (int64, bool) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, false
	}
	if b < 0 && a < math.MinInt64-b {
		return 0, false
	}
	return a + b, true
}

// PriceWithSKUs computes a full breakdown like Price, additionally checking
// whether any line SKU starts with one of ShippingFreeSKUPrefixes to waive
// the flat shipping fee.
func (p PricingConfig) PriceWithSKUs(subtotalCents, discountCents int64, skus []string) PricingBreakdown {
	taxableBase := subtotalCents - discountCents
	if taxableBase < 0 {
		taxableBase = 0
	}

	var taxCents, afterTax int64
	switch {
	case p.TaxRate <= 0:
		afterTax = taxableBase
	case p.TaxInclusive:
		preTax := int64(math.Round(float64(taxableBase) / (1 + p.TaxRate)))
		taxCents = taxableBase - preTax
		afterTax = taxableBase
	default:
		taxCents = int64(math.Round(float64(taxableBase) * p.TaxRate))
		var ok bool
		afterTax, ok = checkedAddInt64(taxableBase, taxCents)
		if !ok {
			afterTax = math.MaxInt64
		}
	}

	var shippingCents int64
	if p.ShippingFlatRateCents > 0 && (p.ShippingFreeAboveCents <= 0 || subtotalCents < p.ShippingFreeAboveCents) && !p.hasFreeShippingSKU(skus) {
		shippingCents = p.ShippingFlatRateCents
	}

	total, ok := checkedAddInt64(afterTax, shippingCents)
	if !ok {
		total = math.MaxInt64
	}
	return PricingBreakdown{
		SubtotalCents: subtotalCents,
		DiscountCents: discountCents,
		TaxCents:      taxCents,
		ShippingCents: shippingCents,
		TotalCents:    total,
	}
}

func (p PricingConfig) hasFreeShippingSKU(skus []string) bool {
	if len(p.ShippingFreeSKUPrefixes) == 0 || len(skus) == 0 {
		return false
	}
	for _, rawSKU := range skus {
		sku := strings.ToUpper(strings.TrimSpace(rawSKU))
		if sku == "" {
			continue
		}
		for _, rawPrefix := range p.ShippingFreeSKUPrefixes {
			prefix := strings.ToUpper(strings.TrimSpace(rawPrefix))
			if prefix != "" && strings.HasPrefix(sku, prefix) {
				return true
			}
		}
	}
	return false
}
