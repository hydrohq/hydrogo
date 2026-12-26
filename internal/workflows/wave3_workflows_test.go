package workflows

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateErrorPreservesValidUTF8(t *testing.T) {
	msg := strings.Repeat("ğ", maxRunErrorBytes)
	got := truncateError(msg)
	if len(got) > maxRunErrorBytes {
		t.Fatalf("len(got) = %d > %d", len(got), maxRunErrorBytes)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("truncateError produced invalid UTF-8: %q", got[len(got)-4:])
	}
}
