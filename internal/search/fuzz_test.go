package search

import (
	"strings"
	"testing"
)

func FuzzSQLiteFTSQuery(f *testing.F) {
	seeds := []string{
		"hydrogo headless cms",
		`"unclosed quote`,
		"foo* OR bar NOT baz()",
		"---!!!???",
		"İstanbul çığ öşü",
		"",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		q := sqliteFTSQuery(input)
		// FTS5 syntax metacharacters outside controlled quoting must never pass raw.
		if strings.ContainsAny(q, "();") {
			t.Fatalf("unexpected raw FTS metacharacter in %q (input=%q)", q, input)
		}
		_ = snippet(input, tokenize(input))
	})
}
