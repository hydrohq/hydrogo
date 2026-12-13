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

func TestInspectFlagsEveryEvasionVariant(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"uppercase innerHTML", "  host.INNERHTML = draft;"},
		{"uppercase document.write", "  DOCUMENT.WRITE(page);"},
		{"value on the next line", "  host.innerHTML ="},
		{"split Svelte raw markup", "  {@html"},
		{"setHTMLUnsafe", "  host.setHTMLUnsafe(draft);"},
		{"setHTML", "  host.setHTML(draft);"},
		{"createContextualFragment", "  range.createContextualFragment(draft);"},
		{"srcdoc property", "  frame.srcdoc = draft;"},
		{"srcdoc attribute", "  frame.setAttribute('srcdoc', draft);"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if problems := inspect("admin/src/routes/x.svelte", tc.line); len(problems) == 0 {
				t.Fatalf("evasion not flagged: %q", tc.line)
			}
		})
	}
}

func TestInspectExemptsOnlyMarkedLines(t *testing.T) {
	source := strings.Join([]string{
		"  doc.write('<!doctype html>'); // htmlguard:allow",
		"  host.innerHTML = draft;",
	}, "\n")
	problems := inspect("admin/src/lib/security/html.ts", source)
	if len(problems) != 1 || !strings.Contains(problems[0], ":2:") {
		t.Fatalf("want only line 2 flagged, got %v", problems)
	}
}

func TestInspectNoLongerExemptsTheWholeSanitizerFile(t *testing.T) {
	source := "  w.document.write('<!doctype html><html></html>');\n"
	if problems := inspect("admin/src/lib/security/html.ts", source); len(problems) != 1 {
		t.Fatalf("an unmarked sink in the sanitizer file must be flagged, got %v", problems)
	}
}
