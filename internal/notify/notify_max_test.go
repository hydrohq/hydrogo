package notify

import (
	"strings"
	"testing"
)

func TestMaskRecipientAndSanitizeErrorMax(t *testing.T) {
	if MaskRecipient("") != "" {
		t.Fatal("expected empty mask")
	}
	if got := MaskRecipient("ab@example.com"); got != "***@example.com" {
		t.Fatalf("short email mask = %q", got)
	}
	if got := MaskRecipient("alice@example.com"); got != "al***@example.com" {
		t.Fatalf("email mask = %q", got)
	}
	if got := MaskRecipient("https://hooks.example.com/secret/path?token=1"); got != "https://hooks.example.com/***" {
		t.Fatalf("webhook mask = %q", got)
	}
	if got := MaskRecipient("+90 555 123 4567"); got != "***4567" {
		t.Fatalf("phone mask = %q", got)
	}
	if got := MaskRecipient("ab"); got != "***" {
		t.Fatalf("short text mask = %q", got)
	}
	if got := MaskRecipient("ops"); got != "o***" {
		t.Fatalf("text mask = %q", got)
	}

	sanitized := SanitizeDeliveryError("failed token=secret123 at https://api.example.com/v1?key=abc " + strings.Repeat("x", 220))
	if strings.Contains(sanitized, "secret123") || strings.Contains(sanitized, "key=abc") {
		t.Fatalf("secret leaked in sanitized error: %q", sanitized)
	}
	if !strings.HasSuffix(sanitized, "...") {
		t.Fatalf("expected truncated ellipsis, got %q", sanitized)
	}
	if SanitizeDeliveryError("  ") != "" {
		t.Fatal("expected empty sanitized error")
	}
}
