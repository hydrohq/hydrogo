package main

import (
	"strings"

	"github.com/hydrohq/hydrogo/internal/config"
)

// hasLicenseFeature reports whether an optional commercial or enterprise
// feature is allowed by the active license configuration. When
// License.Required is false (local development or open-core builds without a
// license enforcement file), it permits enabled add-ons to run; when
// License.Required is true, it fails closed unless the feature (or "*"/"all")
// is explicitly listed in License.Features.
func hasLicenseFeature(cfg config.Config, feature string) bool {
	normalized := strings.ToLower(strings.TrimSpace(feature))
	if normalized == "" {
		return false
	}
	if !cfg.License.Required {
		return true
	}
	for _, entry := range cfg.License.Features {
		candidate := strings.ToLower(strings.TrimSpace(entry))
		if candidate == normalized || candidate == "*" || candidate == "all" {
			return true
		}
	}
	return false
}
