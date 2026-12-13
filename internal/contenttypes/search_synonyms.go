package contenttypes

import (
	"fmt"
	"strings"

	"github.com/hydrohq/hydrogo/internal/canonical"
)

// SearchSynonym declares a bidirectional synonym group (Term == "") or one-way
// expansion (Term -> Synonyms), optionally restricted to one canonical Locale.
type SearchSynonym struct {
	Locale   string   `json:"locale,omitempty" yaml:"locale,omitempty"`
	Term     string   `json:"term,omitempty" yaml:"term,omitempty"`
	Synonyms []string `json:"synonyms,omitempty" yaml:"synonyms,omitempty"`
}

func validateSearchSynonyms(rules []SearchSynonym) error {
	if len(rules) > 256 {
		return fmt.Errorf("search_synonyms exceeds maximum of 256 rules")
	}
	for i, rule := range rules {
		if strings.ContainsAny(rule.Locale, "\r\n\x00") || strings.ContainsAny(rule.Term, "\r\n\x00") {
			return fmt.Errorf("search_synonyms[%d] contains invalid control characters", i)
		}
		if trimmedLocale := strings.TrimSpace(rule.Locale); trimmedLocale != "" {
			loc := canonical.Locale(trimmedLocale)
			if len(loc) < 2 || len(loc) > 16 || strings.ContainsAny(loc, "_ ") {
				return fmt.Errorf("search_synonyms[%d] has invalid locale %q", i, rule.Locale)
			}
		}
		if len(rule.Synonyms) > 16 {
			return fmt.Errorf("search_synonyms[%d] exceeds maximum of 16 synonyms", i)
		}
		seen := make(map[string]bool, len(rule.Synonyms))
		distinct := 0
		for _, raw := range rule.Synonyms {
			if strings.ContainsAny(raw, "\r\n\x00") {
				return fmt.Errorf("search_synonyms[%d] contains invalid control characters", i)
			}
			norm := strings.ToLower(strings.TrimSpace(raw))
			if norm == "" {
				return fmt.Errorf("search_synonyms[%d] contains an empty synonym", i)
			}
			if !seen[norm] {
				seen[norm] = true
				distinct++
			}
		}
		if strings.TrimSpace(rule.Term) != "" {
			if distinct < 1 {
				return fmt.Errorf("search_synonyms[%d] requires at least 1 synonym for term %q", i, rule.Term)
			}
		} else if distinct < 2 {
			return fmt.Errorf("search_synonyms[%d] equivalence group requires at least 2 distinct synonyms", i)
		}
	}
	return nil
}
