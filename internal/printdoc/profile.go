// Package printdoc provides XSS-safe html/template document rendering with
// @media print CSS profiles (A4, A5, 80mm) and an optional external PDF sidecar
// contract. Core has zero Chromium dependency.
package printdoc

import (
	"fmt"
	"strings"
)

// Profile identifies a physical paper / print layout profile.
type Profile string

const (
	ProfileA4   Profile = "A4"
	ProfileA5   Profile = "A5"
	Profile80mm Profile = "80mm"
)

// ValidProfiles returns all supported print page profiles in display order.
func ValidProfiles() []Profile {
	return []Profile{ProfileA4, ProfileA5, Profile80mm}
}

// ParseProfile normalizes and validates a print profile name.
// Empty string returns the fallback profile.
func ParseProfile(raw string, fallback Profile) (Profile, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if fallback == "" {
			return ProfileA4, nil
		}
		return fallback, nil
	}
	switch strings.ToLower(trimmed) {
	case "a4":
		return ProfileA4, nil
	case "a5":
		return ProfileA5, nil
	case "80mm", "thermal", "80":
		return Profile80mm, nil
	default:
		return "", fmt.Errorf("unsupported print profile %q (allowed: A4, A5, 80mm)", raw)
	}
}
