package mailer

import (
	"crypto/tls"
	"errors"
	"strings"
	"testing"
)

func TestTLSVersionAndSpoolErrorHelpersMax(t *testing.T) {
	if got := tlsVersionName(tls.VersionTLS13); got != "TLS 1.3" {
		t.Fatalf("tls13 = %q", got)
	}
	if got := tlsVersionName(tls.VersionTLS12); got != "TLS 1.2" {
		t.Fatalf("tls12 = %q", got)
	}
	if got := tlsVersionName(0); got == "" {
		t.Fatal("expected fallback tls version name")
	}

	if boundedSpoolError(nil) != "" {
		t.Fatal("expected empty error for nil")
	}
	longErr := errors.New(strings.Repeat("e", MaxSpoolErrorBytes+50))
	if got := boundedSpoolError(longErr); len(got) != MaxSpoolErrorBytes {
		t.Fatalf("expected bounded length %d, got %d", MaxSpoolErrorBytes, len(got))
	}
	if got := BoundSpoolError("  hello  "); got != "hello" {
		t.Fatalf("BoundSpoolError trim = %q", got)
	}

	// validMailEndpointURL rejects non-http schemes and empty hosts.
	if validMailEndpointURL("ftp://mail.example.com") {
		t.Fatal("expected ftp scheme rejected")
	}
	if validMailEndpointURL("http://mail.example.com/send") {
		t.Fatal("expected plain http rejected")
	}
	if !validMailEndpointURL("https://mail.example.com/send") {
		t.Fatal("expected valid https URL")
	}
}
