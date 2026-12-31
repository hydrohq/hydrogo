package geolocation

import (
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestMaxMindAndResolverEdgeCases(t *testing.T) {
	if _, err := OpenMaxMind(filepath.Join(t.TempDir(), "missing.mmdb")); err == nil {
		t.Fatal("expected missing mmdb error")
	}
	badFile := filepath.Join(t.TempDir(), "bad.mmdb")
	if err := os.WriteFile(badFile, []byte("not-a-maxmind-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenMaxMind(badFile); err == nil {
		t.Fatal("expected corrupt mmdb error")
	}

	var nilDB *MaxMindDatabase
	if err := nilDB.Close(); err != nil {
		t.Fatalf("nil Close: %v", err)
	}
	if loc, ok := nilDB.Lookup(netip.MustParseAddr("8.8.8.8")); ok || loc != (Location{}) {
		t.Fatalf("nil Lookup = %+v, %v", loc, ok)
	}
	emptyDB := &MaxMindDatabase{}
	if err := emptyDB.Close(); err != nil {
		t.Fatalf("empty Close: %v", err)
	}

	if r := (Resolver{}).ResolveRequest(nil); r != (Location{}) {
		t.Fatalf("nil request = %+v", r)
	}
	if (Resolver{}).IsTrustedProxy(netip.Addr{}) {
		t.Fatal("invalid IP must not be trusted")
	}
	// Too many proxy ranges rejected.
	tooMany := make([]string, 257)
	for i := range tooMany {
		tooMany[i] = "10.0.0.0/24"
	}
	if _, err := ParseTrustedProxyRanges(tooMany); err != ErrInvalidProxyRange {
		t.Fatalf("expected ErrInvalidProxyRange, got %v", err)
	}
	if CountryFlag("XX") != "" || CountryFlag("T1") != "" || CountryFlag("US") == "" {
		t.Fatal("CountryFlag mismatch")
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("CF-Connecting-IP", "8.8.8.8")
	req.Header.Set("CF-IPCountry", "tr")
	res := Resolver{TrustedProxyRanges: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	if loc := res.ResolveRequest(req); loc.CountryCode != "TR" {
		t.Fatalf("expected CF-IPCountry TR, got %+v", loc)
	}
}
