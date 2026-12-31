package storefront

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExternalStorefrontHelpersMax(t *testing.T) {
	s := &ExternalStorefront{}
	for ext, want := range map[string]string{
		".js":   "javascript",
		".mjs":  "javascript",
		".css":  "text/css",
		".svg":  "image/svg+xml",
		".json": "application/json",
	} {
		rec := httptest.NewRecorder()
		s.setMimeType(rec, "asset"+ext)
		if got := rec.Header().Get("Content-Type"); !strings.Contains(got, want) {
			t.Fatalf("setMimeType(%s) = %q, want substring %q", ext, got, want)
		}
	}

	// RunSupervisor returns immediately when command is empty.
	s.RunSupervisor(context.Background())

	if !waitContextDelay(context.Background(), time.Millisecond) {
		t.Fatal("expected waitContextDelay to finish true")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitContextDelay(ctx, time.Second) {
		t.Fatal("expected canceled waitContextDelay to return false")
	}

	if html := getStartingHTML(); len(html) == 0 {
		t.Fatal("expected non-empty starting HTML")
	}
}
