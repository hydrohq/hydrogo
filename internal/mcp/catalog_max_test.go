package mcp

import (
	"net/http/httptest"
	"testing"
)

func TestCatalogSummaryAndStdioWriter(t *testing.T) {
	base := CatalogSummary(false)
	if len(base) != 5 {
		t.Fatalf("CatalogSummary(false) = %d tools, want 5", len(base))
	}
	withWF := CatalogSummary(true)
	if len(withWF) != 7 {
		t.Fatalf("CatalogSummary(true) = %d tools, want 7", len(withWF))
	}
	seen := map[string]bool{}
	for _, tool := range withWF {
		if tool.Name == "" || tool.Description == "" || tool.Category == "" {
			t.Fatalf("incomplete tool summary: %+v", tool)
		}
		seen[tool.Name] = true
	}
	if !seen["workflow_list"] || !seen["workflow_runs"] {
		t.Fatalf("missing workflow tools in CatalogSummary(true): %+v", seen)
	}

	rw := &stdioResponseWriter{header: httptest.NewRecorder().Header()}
	rw.WriteHeader(204)
	if rw.status != 204 {
		t.Fatalf("stdioResponseWriter status = %d, want 204", rw.status)
	}
}
