package requestmeta

import (
	"context"
	"net/http"
	"strings"
)

// Provenance carries origin network and node location metadata for audit events.
type Provenance struct {
	IP      string `json:"ip,omitempty"`
	Country string `json:"country,omitempty"`
	Node    string `json:"node,omitempty"`
	Region  string `json:"region,omitempty"`
}

// IsEmpty reports whether every provenance field is blank.
func (p Provenance) IsEmpty() bool {
	return p.IP == "" && p.Country == "" && p.Node == "" && p.Region == ""
}

type provenanceKey struct{}

// WithProvenance attaches request origin/node provenance to ctx.
func WithProvenance(ctx context.Context, p Provenance) context.Context {
	if ctx == nil || p.IsEmpty() {
		return ctx
	}
	return context.WithValue(ctx, provenanceKey{}, p)
}

// ProvenanceFromContext returns the stamped origin/node provenance from ctx, if present.
func ProvenanceFromContext(ctx context.Context) (Provenance, bool) {
	if ctx == nil {
		return Provenance{}, false
	}
	p, ok := ctx.Value(provenanceKey{}).(Provenance)
	if !ok || p.IsEmpty() {
		return Provenance{}, false
	}
	return p, true
}

// ProvenanceMiddleware stamps resolved client IP, optional GeoIP country, node ID,
// and region onto the request context after edge IP extraction.
func ProvenanceMiddleware(node, region string, countryLookup func(*http.Request) string) func(http.Handler) http.Handler {
	cleanNode := strings.TrimSpace(node)
	cleanRegion := strings.TrimSpace(region)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var country string
			if countryLookup != nil {
				country = strings.ToUpper(strings.TrimSpace(countryLookup(r)))
			}
			prov := Provenance{
				IP:      strings.TrimSpace(ClientIP(r)),
				Country: country,
				Node:    cleanNode,
				Region:  cleanRegion,
			}
			if !prov.IsEmpty() {
				r = r.WithContext(WithProvenance(r.Context(), prov))
			}
			next.ServeHTTP(w, r)
		})
	}
}
