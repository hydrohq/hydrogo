package storefront

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
)

func TestWave3ExternalStorefrontForwardedHeadersAndLongLogs(t *testing.T) {
	var gotHost, gotProto string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Header.Get("X-Forwarded-Host")
		gotProto = r.Header.Get("X-Forwarded-Proto")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	es, err := NewExternalStorefront(config.ExternalStorefrontConfig{
		Upstream: upstream.URL,
	}, logger)
	if err != nil {
		t.Fatalf("new external storefront: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "http://shop.example.test/hello", nil)
	req.Host = "shop.example.test"
	req.RemoteAddr = "203.0.113.10:54321"
	req.Header.Set("X-Forwarded-Host", "evil.example.test")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	es.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if gotHost != "shop.example.test" {
		t.Fatalf("expected spoofed X-Forwarded-Host to be overwritten with shop.example.test, got %q", gotHost)
	}
	if gotProto != "http" {
		t.Fatalf("expected spoofed X-Forwarded-Proto to be overwritten with http, got %q", gotProto)
	}

	// streamLogs must drain >64 KiB single lines cleanly without error or stalling.
	bigLine := strings.Repeat("x", 80<<10) + "\ntrailing\n"
	es.streamLogs(io.NopCloser(strings.NewReader(bigLine)), "stdout")
	out := logBuf.String()
	if !strings.Contains(out, "[truncated]") || !strings.Contains(out, "trailing") {
		t.Fatalf("expected truncated marker and trailing log line, got len=%d", len(out))
	}
}
