package commerce

import (
	"testing"
	"time"
)

func FuzzValidateOrderAndCoupon(f *testing.F) {
	f.Add("SAVE10", "percent", int64(10), int64(10000), int64(0))
	f.Add("OVER100", "percent", int64(150), int64(10000), int64(0))
	f.Add("FLAT50", "fixed", int64(5000), int64(2000), int64(1000))
	f.Add("NEGVAL", "percent", int64(-34), int64(10000), int64(0))
	f.Add("NEGSUB", "fixed", int64(100), int64(-100), int64(-500))
	f.Add("", "percent", int64(150), int64(-500), int64(-1))
	f.Add("BAD CODE!", "unknown", int64(0), int64(0), int64(0))

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, code, kind string, value, subtotal, minSub int64) {
		dc := DiscountCode{
			Code:             code,
			Kind:             DiscountKind(kind),
			Value:            value,
			MinSubtotalCents: minSub,
			Active:           true,
		}
		discount, err := dc.DiscountFor(subtotal, now)
		if err != nil {
			return
		}
		if discount < 0 {
			t.Fatalf("negative discount %d for subtotal %d", discount, subtotal)
		}
		if subtotal >= 0 && discount > subtotal {
			t.Fatalf("discount %d exceeded subtotal %d", discount, subtotal)
		}
	})
}
