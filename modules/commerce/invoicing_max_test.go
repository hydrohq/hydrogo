package commerce

import "testing"

func TestMinMaxInt64Max(t *testing.T) {
	if minInt64(2, 5) != 2 || minInt64(5, 2) != 2 {
		t.Fatal("minInt64 mismatch")
	}
	if maxInt64(2, 5) != 5 || maxInt64(5, 2) != 5 {
		t.Fatal("maxInt64 mismatch")
	}
}
