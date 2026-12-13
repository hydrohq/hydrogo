package search

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/hydrohq/hydrogo/internal/canonical"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

const (
	// MaxSynonymRules caps total synonym rules considered per query or index sync.
	MaxSynonymRules = 256
	// MaxSynonymsPerGroup caps items inside one equivalence group or one-way alias list.
	MaxSynonymsPerGroup = 16
	// MaxSynonymExpansionsPerToken caps expanded variants emitted for one query token.
	MaxSynonymExpansionsPerToken = 16
	// MaxQueryTokens caps tokenized query terms before synonym expansion.
	MaxQueryTokens = 12
	// MaxExpandedQueryStrings caps fan-out query strings sent to /multi-search.
	MaxExpandedQueryStrings = 6
)

// SynonymRule defines either a bidirectional equivalence group (when Term == "")
// or a one-way expansion from Term -> Synonyms (typographical fixes or aliases),
// optionally restricted to one canonical Locale.
type SynonymRule struct {
	Locale   string   `json:"locale,omitempty" yaml:"locale,omitempty"`
	Term     string   `json:"term,omitempty" yaml:"term,omitempty"`
	Synonyms []string `json:"synonyms,omitempty" yaml:"synonyms,omitempty"`
}

// SynonymDictionary is a compiled, locale-filtered lookup table for query-time
// search expansion.
type SynonymDictionary struct {
	globalByTerm map[string][]string
	localByTerm  map[string][]string
}

// SynonymsFromDefinitions converts collection content-type search_synonyms
// declarations into normalized search.SynonymRule slices.
func SynonymsFromDefinitions(defs ...contenttypes.Definition) []SynonymRule {
	var out []SynonymRule
	for _, def := range defs {
		for _, rule := range def.SearchSynonyms {
			out = append(out, SynonymRule{
				Locale:   rule.Locale,
				Term:     rule.Term,
				Synonyms: append([]string(nil), rule.Synonyms...),
			})
		}
	}
	return out
}

// MergeSynonymRules combines synonym slices up to MaxSynonymRules.
func MergeSynonymRules(groups ...[]SynonymRule) []SynonymRule {
	var merged []SynonymRule
	for _, group := range groups {
		for _, rule := range group {
			merged = append(merged, SynonymRule{
				Locale:   rule.Locale,
				Term:     rule.Term,
				Synonyms: append([]string(nil), rule.Synonyms...),
			})
			if len(merged) >= MaxSynonymRules {
				return merged
			}
		}
	}
	return merged
}

// ValidateSynonymRules verifies bounds, locale codes, control characters, and
// minimum term counts for declarative search synonym rules.
func ValidateSynonymRules(rules []SynonymRule) error {
	if len(rules) > MaxSynonymRules {
		return fmt.Errorf("search_synonyms exceeds maximum of %d rules", MaxSynonymRules)
	}
	for i, rule := range rules {
		if hasControlChars(rule.Locale) || hasControlChars(rule.Term) {
			return fmt.Errorf("search_synonyms[%d] contains invalid control characters", i)
		}
		if trimmedLocale := strings.TrimSpace(rule.Locale); trimmedLocale != "" {
			if !isValidSynonymLocale(canonical.Locale(trimmedLocale)) {
				return fmt.Errorf("search_synonyms[%d] has invalid locale %q", i, rule.Locale)
			}
		}
		if len(rule.Synonyms) > MaxSynonymsPerGroup {
			return fmt.Errorf("search_synonyms[%d] exceeds maximum of %d synonyms", i, MaxSynonymsPerGroup)
		}
		seen := make(map[string]bool, len(rule.Synonyms))
		distinct := make([]string, 0, len(rule.Synonyms))
		for _, raw := range rule.Synonyms {
			if hasControlChars(raw) {
				return fmt.Errorf("search_synonyms[%d] synonym contains invalid control characters", i)
			}
			norm := normalizeSynonymPhrase(raw)
			if norm == "" {
				return fmt.Errorf("search_synonyms[%d] contains an empty synonym entry", i)
			}
			if !seen[norm] {
				seen[norm] = true
				distinct = append(distinct, norm)
			}
		}
		termNorm := normalizeSynonymPhrase(rule.Term)
		if strings.TrimSpace(rule.Term) != "" {
			if termNorm == "" {
				return fmt.Errorf("search_synonyms[%d].term must contain searchable letters or digits", i)
			}
			if len(distinct) < 1 {
				return fmt.Errorf("search_synonyms[%d] requires at least 1 synonym for one-way term %q", i, rule.Term)
			}
		} else if len(distinct) < 2 {
			return fmt.Errorf("search_synonyms[%d] equivalence group requires at least 2 distinct terms", i)
		}
	}
	return nil
}

// CompileSynonymDictionary compiles rules applicable to locale into fast lookup maps.
// Global rules (Locale == "") apply to every query; locale rules apply only when
// query locale matches after canonical normalization.
func CompileSynonymDictionary(rules []SynonymRule, locale string) SynonymDictionary {
	dict := SynonymDictionary{
		globalByTerm: make(map[string][]string),
		localByTerm:  make(map[string][]string),
	}
	targetLocale := canonical.Locale(locale)
	for idx, rule := range rules {
		if idx >= MaxSynonymRules {
			break
		}
		ruleLocale := canonical.Locale(rule.Locale)
		if strings.TrimSpace(rule.Locale) != "" {
			if targetLocale == "" || ruleLocale != targetLocale {
				continue
			}
		}
		targetMap := dict.globalByTerm
		if ruleLocale != "" {
			targetMap = dict.localByTerm
		}
		addCompiledRule(targetMap, rule)
	}
	return dict
}

func addCompiledRule(target map[string][]string, rule SynonymRule) {
	syns := normalizeDistinctList(rule.Synonyms, MaxSynonymsPerGroup)
	termNorm := normalizeSynonymPhrase(rule.Term)
	if termNorm != "" {
		appendExpansions(target, termNorm, syns)
		return
	}
	if len(syns) < 2 {
		return
	}
	for _, src := range syns {
		others := make([]string, 0, len(syns)-1)
		for _, candidate := range syns {
			if candidate != src {
				others = append(others, candidate)
			}
		}
		appendExpansions(target, src, others)
	}
}

func appendExpansions(target map[string][]string, key string, values []string) {
	existing := target[key]
	for _, v := range values {
		if v == "" || v == key || slices.Contains(existing, v) {
			continue
		}
		if len(existing) >= MaxSynonymExpansionsPerToken {
			break
		}
		existing = append(existing, v)
	}
	if len(existing) > 0 {
		target[key] = existing
	}
}

// Lookup returns normalized expansions for a single term (excluding the term itself)
// and reports whether a locale-specific rule contributed.
func (d SynonymDictionary) Lookup(term string) (expansions []string, fromLocale bool) {
	norm := normalizeSynonymPhrase(term)
	if norm == "" {
		return nil, false
	}
	seen := make(map[string]bool)
	var out []string
	for _, v := range d.globalByTerm[norm] {
		if !seen[v] && v != norm {
			seen[v] = true
			out = append(out, v)
		}
	}
	for _, v := range d.localByTerm[norm] {
		fromLocale = true
		if !seen[v] && v != norm {
			seen[v] = true
			out = append(out, v)
		}
	}
	if len(out) > MaxSynonymExpansionsPerToken {
		out = out[:MaxSynonymExpansionsPerToken]
	}
	return out, fromLocale
}

// MeilisearchSynonymsMap builds a Meilisearch /settings/synonyms payload for all
// rules matching locale (pass "" to include only locale-neutral global rules).
func MeilisearchSynonymsMap(rules []SynonymRule, locale string) map[string][]string {
	dict := CompileSynonymDictionary(rules, locale)
	merged := make(map[string][]string, len(dict.globalByTerm)+len(dict.localByTerm))
	for k, vals := range dict.globalByTerm {
		merged[k] = append([]string(nil), vals...)
	}
	for k, vals := range dict.localByTerm {
		appendExpansions(merged, k, vals)
	}
	return merged
}

type queryGroup struct {
	original   string
	variants   []string
	fromLocale bool
}

// expandQueryGroups tokenizes input text and resolves per-token synonym variants.
// It returns groups, whether any token was expanded by a synonym rule, and whether
// any locale-specific synonym rule matched.
func expandQueryGroups(input string, dict SynonymDictionary) (groups []queryGroup, expanded bool, localeExpanded bool) {
	tokens := extractAlphaNumTokens(input)
	if len(tokens) == 0 {
		return nil, false, false
	}
	if len(tokens) > MaxQueryTokens {
		tokens = tokens[:MaxQueryTokens]
	}
	groups = make([]queryGroup, 0, len(tokens))
	for _, tok := range tokens {
		lower := strings.ToLower(tok)
		variants := []string{tok}
		syns, fromLocale := dict.Lookup(lower)
		if len(syns) > 0 {
			expanded = true
			if fromLocale {
				localeExpanded = true
			}
			for _, syn := range syns {
				if syn != lower && !slices.Contains(variants, syn) {
					variants = append(variants, syn)
				}
			}
		}
		groups = append(groups, queryGroup{
			original:   tok,
			variants:   variants,
			fromLocale: fromLocale,
		})
	}
	return groups, expanded, localeExpanded
}

// ExpandQueryStrings generates bounded alternative query strings (original first)
// for engines without query-side boolean OR syntax, such as Meilisearch fallback.
func ExpandQueryStrings(input string, dict SynonymDictionary, maxVariants int) (queries []string, localeMatched bool) {
	groups, expanded, localeExpanded := expandQueryGroups(input, dict)
	if len(groups) == 0 {
		return nil, false
	}
	if maxVariants <= 0 || maxVariants > MaxExpandedQueryStrings {
		maxVariants = MaxExpandedQueryStrings
	}
	baseWords := make([]string, len(groups))
	for i, g := range groups {
		baseWords[i] = g.original
	}
	base := strings.Join(baseWords, " ")
	queries = []string{base}
	if !expanded {
		return queries, false
	}
	for i, g := range groups {
		for _, alt := range g.variants[1:] {
			if len(queries) >= maxVariants {
				return queries, localeExpanded
			}
			replaced := append([]string(nil), baseWords...)
			replaced[i] = alt
			candidate := strings.Join(replaced, " ")
			if !slices.Contains(queries, candidate) {
				queries = append(queries, candidate)
			}
		}
	}
	return queries, localeExpanded
}

func sqliteFTSQueryWithSynonyms(input string, dict SynonymDictionary) string {
	groups, expanded, _ := expandQueryGroups(input, dict)
	if len(groups) == 0 {
		return ""
	}
	if !expanded {
		terms := make([]string, 0, len(groups))
		for _, g := range groups {
			cleaned := strings.ReplaceAll(g.original, `"`, "")
			if cleaned != "" {
				terms = append(terms, `"`+cleaned+`"*`)
			}
		}
		return strings.Join(terms, " AND ")
	}
	clauses := make([]string, 0, len(groups))
	for _, g := range groups {
		parts := make([]string, 0, len(g.variants))
		for _, variant := range g.variants {
			words := extractAlphaNumTokens(variant)
			if len(words) == 0 {
				continue
			}
			if len(words) == 1 {
				parts = append(parts, `"`+words[0]+`"*`)
				continue
			}
			phraseWords := make([]string, 0, len(words))
			for _, w := range words {
				phraseWords = append(phraseWords, `"`+w+`"*`)
			}
			parts = append(parts, `(`+strings.Join(phraseWords, " AND ")+`)`)
		}
		switch len(parts) {
		case 0:
		case 1:
			clauses = append(clauses, parts[0])
		default:
			clauses = append(clauses, `(`+strings.Join(parts, " OR ")+`)`)
		}
	}
	return strings.Join(clauses, " AND ")
}

func postgresTSQueryWithSynonyms(input string, dict SynonymDictionary) (string, bool) {
	groups, expanded, _ := expandQueryGroups(input, dict)
	if len(groups) == 0 || !expanded {
		return "", false
	}
	clauses := make([]string, 0, len(groups))
	for _, g := range groups {
		parts := make([]string, 0, len(g.variants))
		for _, variant := range g.variants {
			words := extractAlphaNumTokens(variant)
			if len(words) == 0 {
				continue
			}
			if len(words) == 1 {
				parts = append(parts, words[0]+`:*`)
				continue
			}
			seq := make([]string, 0, len(words))
			for _, w := range words {
				seq = append(seq, w+`:*`)
			}
			parts = append(parts, `(`+strings.Join(seq, " <-> ")+`)`)
		}
		switch len(parts) {
		case 0:
		case 1:
			clauses = append(clauses, parts[0])
		default:
			clauses = append(clauses, `(`+strings.Join(parts, " | ")+`)`)
		}
	}
	if len(clauses) == 0 {
		return "", false
	}
	return strings.Join(clauses, " & "), true
}

func mysqlFTSQueryWithSynonyms(input string, dict SynonymDictionary) (string, bool) {
	groups, expanded, _ := expandQueryGroups(input, dict)
	if len(groups) == 0 || !expanded {
		return "", false
	}
	clauses := make([]string, 0, len(groups))
	for _, g := range groups {
		parts := make([]string, 0, len(g.variants))
		for _, variant := range g.variants {
			words := extractAlphaNumTokens(variant)
			if len(words) == 0 {
				continue
			}
			if len(words) == 1 {
				parts = append(parts, words[0]+`*`)
				continue
			}
			parts = append(parts, `"`+strings.Join(words, " ")+`"`)
		}
		switch len(parts) {
		case 0:
		case 1:
			clauses = append(clauses, `+`+parts[0])
		default:
			clauses = append(clauses, `+(`+strings.Join(parts, " ")+`)`)
		}
	}
	if len(clauses) == 0 {
		return "", false
	}
	return strings.Join(clauses, " "), true
}

func extractAlphaNumTokens(input string) []string {
	return strings.FieldsFunc(input, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func normalizeSynonymPhrase(raw string) string {
	tokens := extractAlphaNumTokens(strings.ToLower(strings.TrimSpace(raw)))
	if len(tokens) == 0 {
		return ""
	}
	return strings.Join(tokens, " ")
}

func normalizeDistinctList(items []string, limit int) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		norm := normalizeSynonymPhrase(raw)
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func hasControlChars(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

func isValidSynonymLocale(loc string) bool {
	if len(loc) < 2 || len(loc) > 16 {
		return false
	}
	for _, r := range loc {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return loc[0] != '-' && loc[len(loc)-1] != '-'
}
