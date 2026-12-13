package main

import (
	"strings"
	"testing"
)

func TestInspectFlagsRawMarkupSinks(t *testing.T) {
	source := strings.Join([]string{
		"<script lang=\"ts\">",
		"  let body = '{@html content}';",
		"  host.innerHTML = draft;",
		"  host.outerHTML = draft;",
		"  host.insertAdjacentHTML('beforeend', draft);",
		"  w.document.write(page);",
		"</script>",
	}, "\n")
	problems := inspect("admin/src/routes/x.svelte", source)
	if len(problems) != 5 {
		t.Fatalf("problems = %d, want 5: %v", len(problems), problems)
	}
}

func TestInspectAllowsClearingAndPlainText(t *testing.T) {
	source := strings.Join([]string{
		"  host.innerHTML = '';",
		"  host.innerHTML = \"\";",
		"  let markup = 'innerHTML is just prose here';",
		"  // draft.innerHTML = body; (a comment)",
		"  el.textContent = value;",
	}, "\n")
	if problems := inspect("admin/src/routes/x.svelte", source); len(problems) != 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
}

func TestInspectAllowsTheSanitizerFileOnly(t *testing.T) {
	source := "  w.document.write('<!doctype html><html></html>');\n"
	if problems := inspect(sanitizerFile, source); len(problems) != 0 {
		t.Fatalf("sanitizer file was flagged: %v", problems)
	}
	if problems := inspect("admin/src/lib/copy.ts", source); len(problems) != 1 {
		t.Fatalf("a copy of the sink outside the sanitizer must be flagged, got %v", problems)
	}
}
