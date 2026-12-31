package printdoc

import (
	"testing"
)

func TestFormatValueAndSafeFuncMapMax(t *testing.T) {
	if got := FormatValue(nil); got != "—" {
		t.Fatalf("nil = %q", got)
	}
	if got := FormatValue(""); got != "—" {
		t.Fatalf("empty string = %q", got)
	}
	if got := FormatValue("hello"); got != "hello" {
		t.Fatalf("string = %q", got)
	}
	if got := FormatValue([]string{}); got != "—" {
		t.Fatalf("empty []string = %q", got)
	}
	if got := FormatValue([]string{"a", "b"}); got != "a, b" {
		t.Fatalf("[]string = %q", got)
	}
	if got := FormatValue([]any{}); got != "—" {
		t.Fatalf("empty []any = %q", got)
	}
	if got := FormatValue([]any{"x", 42, nil}); got != "x, 42, —" {
		t.Fatalf("[]any = %q", got)
	}
	if got := FormatValue(map[string]any{}); got != "—" {
		t.Fatalf("empty map = %q", got)
	}
	if got := FormatValue(map[string]any{"k": "v"}); got == "—" || got == "" {
		t.Fatalf("non-empty map = %q", got)
	}
	fm := safeFuncMap()
	addFn := fm["add"].(func(int, int) int)
	if addFn(2, 3) != 5 {
		t.Fatalf("add(2,3) != 5")
	}
	fmtFn := fm["formatVal"].(func(any) string)
	if fmtFn("ok") != "ok" {
		t.Fatalf("formatVal(ok) != ok")
	}
}
