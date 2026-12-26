package server

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/observability"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/security"
)

func TestCustomCodeWriterEmptyAndOverflowStreaming(t *testing.T) {
	// 1. Empty implicit-200 response must not panic on WriteHeader(0).
	mw := CustomCodeMiddleware(func(*http.Request) (string, string) {
		return `<script src="https://cdn.example.com/a.js"></script>`, ""
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/empty", nil)
	req.Header.Set("Accept", "text/html")
	mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected implicit 200 OK, got %d", rec.Code)
	}

	// 2. Large >2MiB response streams through without dropping bytes.
	payload := bytes.Repeat([]byte("a"), customCodeResponseLimit+1024)
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/big", nil)
	req2.Header.Set("Accept", "text/html")
	mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(payload)
	})).ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || rec2.Body.Len() != len(payload) {
		t.Fatalf("expected streamed len=%d status=200, got len=%d status=%d", len(payload), rec2.Body.Len(), rec2.Code)
	}
}

func TestHijackThroughErrorAndLoggingMiddlewareRecords101(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	loggedDone := make(chan struct{})
	inner := observability.LoggingMiddleware(logger)(
		security.ErrorMiddleware(
			observability.HTMLCommentMiddleware(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					conn, rw, err := http.NewResponseController(w).Hijack()
					if err != nil {
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
					defer conn.Close()
					_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\n\r\n")
					_ = rw.Flush()
				}),
			),
		),
	)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(loggedDone)
		inner.ServeHTTP(w, r)
	})

	srv := httptest.NewServer(handler)
	defer srv.Close()

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("GET /ws HTTP/1.1\r\nHost: localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n"))
	buf := make([]byte, 128)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _ := conn.Read(buf)
	if !strings.Contains(string(buf[:n]), "101 Switching Protocols") {
		t.Fatalf("unexpected upgrade response: %q", string(buf[:n]))
	}
	_ = conn.Close()
	select {
	case <-loggedDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for LoggingMiddleware to finish")
	}

	logOut := logs.String()
	if !strings.Contains(logOut, `"status":101`) {
		t.Fatalf("expected status 101 in log output, got: %s", logOut)
	}
	if strings.Contains(logOut, "WriteHeader on hijacked") {
		t.Fatalf("unexpected hijacked WriteHeader warning: %s", logOut)
	}
}

func TestServeListenerGracefulShutdownCancelsSSE(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	started := make(chan struct{})
	cfg := Config{
		ShutdownTimeout: 2 * time.Second,
		Routes: []router.Route{
			{
				Pattern: "GET /api/v1/test-stream/events",
				Access:  router.Public,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					w.WriteHeader(http.StatusOK)
					_ = http.NewResponseController(w).Flush()
					close(started)
					<-r.Context().Done()
				}),
			},
		},
	}
	done := make(chan error, 1)
	go func() {
		done <- serveListener(ctx, cfg, ln)
	}()

	reqCtx, reqCancel := context.WithCancel(context.Background())
	defer reqCancel()
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, "http://"+ln.Addr().String()+"/api/v1/test-stream/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open sse: %v", err)
	}
	defer resp.Body.Close()
	<-started

	shutdownStart := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected serveListener err: %v", err)
		}
		if time.Since(shutdownStart) > 1500*time.Millisecond {
			t.Fatalf("shutdown took too long: %s", time.Since(shutdownStart))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server shutdown hung with open SSE client")
	}
}
