package security

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/hydrohq/hydrogo/internal/requestmeta"
)

// AdminFence restricts /admin and /api/v1/admin/ requests by source CIDR/IP and offline GeoIP country code.
type AdminFence struct {
	AllowedCIDRs     []netip.Prefix
	AllowedCountries map[string]struct{}
	CountryLookup    func(r *http.Request, ip netip.Addr) string
}

// NewAdminFence builds an AdminFence from operator CIDR/IP and ISO-3166 alpha-2 country lists.
// Returns nil when both lists are empty.
func NewAdminFence(cidrs []string, countries []string, lookup func(*http.Request, netip.Addr) string) (*AdminFence, error) {
	if len(cidrs) == 0 && len(countries) == 0 {
		return nil, nil
	}
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, raw := range cidrs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(trimmed); err == nil {
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid admin allowed CIDR/IP %q: %w", raw, err)
		}
		addr = addr.Unmap()
		bits := 32
		if addr.Is6() {
			bits = 128
		}
		prefixes = append(prefixes, netip.PrefixFrom(addr, bits))
	}

	countrySet := make(map[string]struct{}, len(countries))
	for _, code := range countries {
		upper := strings.ToUpper(strings.TrimSpace(code))
		if upper == "" {
			continue
		}
		if len(upper) != 2 {
			return nil, fmt.Errorf("invalid admin allowed country code %q", code)
		}
		countrySet[upper] = struct{}{}
	}
	if len(prefixes) == 0 && len(countrySet) == 0 {
		return nil, nil
	}
	return &AdminFence{
		AllowedCIDRs:     prefixes,
		AllowedCountries: countrySet,
		CountryLookup:    lookup,
	}, nil
}

// IsAdminFencePath reports whether path belongs to Admin Studio UI or Admin APIs.
func IsAdminFencePath(path string) bool {
	return path == "/admin" || strings.HasPrefix(path, "/admin/") || strings.HasPrefix(path, "/api/v1/admin/")
}

// Middleware enforces fail-closed IP/CIDR and country rules on admin paths.
func (f *AdminFence) Middleware(next http.Handler) http.Handler {
	if f == nil || (len(f.AllowedCIDRs) == 0 && len(f.AllowedCountries) == 0) {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsAdminFencePath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		ip, err := netip.ParseAddr(strings.TrimSpace(requestmeta.ClientIP(r)))
		if err != nil || !ip.IsValid() {
			writeAdminFenceForbidden(w, r)
			return
		}
		ip = ip.Unmap()
		if len(f.AllowedCIDRs) > 0 && !f.matchesCIDR(ip) {
			writeAdminFenceForbidden(w, r)
			return
		}
		if len(f.AllowedCountries) > 0 {
			var country string
			if f.CountryLookup != nil {
				country = strings.ToUpper(strings.TrimSpace(f.CountryLookup(r, ip)))
			}
			if _, ok := f.AllowedCountries[country]; !ok {
				writeAdminFenceForbidden(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (f *AdminFence) matchesCIDR(ip netip.Addr) bool {
	for _, prefix := range f.AllowedCIDRs {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func writeAdminFenceForbidden(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "forbidden"})
		return
	}
	http.Error(w, "forbidden", http.StatusForbidden)
}
