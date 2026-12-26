package commerce

import (
	"math"
	"testing"
)

func TestCheckedInt64ArithmeticDetectsOverflow(t *testing.T) {
	if _, ok := checkedMulInt64(math.MaxInt64, 2); ok {
		t.Fatal("expected mul overflow")
	}
	if got, ok := checkedMulInt64(1999, 3); !ok || got != 5997 {
		t.Fatalf("got %d ok=%v, want 5997 true", got, ok)
	}
	if _, ok := checkedAddInt64(math.MaxInt64, 1); ok {
		t.Fatal("expected add overflow")
	}
	if got, ok := checkedAddInt64(100, 250); !ok || got != 350 {
		t.Fatalf("got %d ok=%v, want 350 true", got, ok)
	}
}
