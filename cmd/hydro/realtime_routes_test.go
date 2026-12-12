package main

import (
	"bufio"
	"context"
	"crypto/sha1" // #nosec G401 G505 -- SHA-1 required by RFC 6455 test client verification
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

func TestRealtimeRoutesAuthorizationAndLiveDelivery(t *testing.T) {
	hub := &realtime.Hub{}
	app := &serveApp{
		cfg: config.Config{
			HTTP:     config.HTTP{PublicOrigin: "https://shop.example.test"},
			Security: config.Security{PublicAPIOrigins: []string{"https://app.example.test"}},
		},
		realtimeHub: hub,
		contentTypes: []contenttypes.Definition{
			{ID: "announcements", Public: true, Realtime: true},
			{ID: "secret_logs", Public: false, Realtime: true},
		},
	}

	// Build full server router wrapper to verify Hijack + SSE streaming through server.NewHandler middlewares.
	httpHandler := server.NewHandler(server.Config{
		Routes:           app.realtimeRoutes(),
		PublicAPIOrigins: app.cfg.Security.PublicAPIOrigins,
	})
	srv := httptest.NewServer(httpHandler)
	defer srv.Close()

	// 1. Anonymous user rejected for staff:commerce with 401.
	unauthResp, err := srv.Client().Get(srv.URL + "/api/v1/realtime/events?channels=staff:commerce")
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon staff channel status = %d, want 401", unauthResp.StatusCode)
	}

	// 2. Anonymous user rejected for private content:secret_logs.
	privResp, err := srv.Client().Get(srv.URL + "/api/v1/realtime/events?channels=content:secret_logs")
	if err != nil {
		t.Fatal(err)
	}
	_ = privResp.Body.Close()
	if privResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon private content status = %d, want 401", privResp.StatusCode)
	}

	// 3. Anonymous user allowed on public:announcements and content:announcements over SSE, receiving rt.Publish.
	sseCtx, cancelSSE := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelSSE()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/v1/realtime/events?channels=public:announcements,content:announcements", nil)
	sseResp, err := srv.Client().Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("sse status = %d, want 200", sseResp.StatusCode)
	}

	reader := bufio.NewReader(sseResp.Body)
	connLine, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(connLine, ": connected") {
		t.Fatalf("expected SSE connected comment, got %q err=%v", connLine, err)
	}

	rt := app.extensionRuntime()
	if err := rt.Publish(context.Background(), "public:announcements", map[string]any{"title": "Launch!"}); err != nil {
		t.Fatalf("rt.Publish failed: %v", err)
	}

	foundEvent := false
	for !foundEvent {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("reading SSE event: %v", err)
		}
		if strings.Contains(line, `"title":"Launch!"`) {
			foundEvent = true
		}
	}

	// 4. Direct unit check of commerce AfterOrderPaid broadcasting to staff:commerce + member:<id>.
	commerceSvc := &commerce.Service{}
	app.wireCommerceHooks(commerceSvc)
	sub, err := hub.SubscribeStream("", []string{"staff:commerce", "member:mem_88"})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	commerceSvc.AfterOrderPaid(context.Background(), commerce.Order{
		ID:          "ord_99",
		OrderNumber: "ORD-99",
		Currency:    "TRY",
		TotalCents:  12900,
		MemberID:    "MEM_88",
	})

	received := map[string]bool{}
	deadline := time.After(2 * time.Second)
	for len(received) < 2 {
		select {
		case ev := <-sub.C:
			received[ev.Topic] = true
		case <-deadline:
			t.Fatalf("timed out waiting for commerce broadcasts; received=%v", received)
		}
	}

	// 5. Full RFC 6455 WebSocket upgrade through server.New middleware stack!
	addr := strings.TrimPrefix(srv.URL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	wsKey := "dGhlIHNhbXBsZSBub25jZQ=="
	h := sha1.New() // #nosec G401 G505
	_, _ = h.Write([]byte(wsKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	wantAccept := base64.StdEncoding.EncodeToString(h.Sum(nil))

	reqRaw := "GET /api/v1/realtime/ws?channels=public:orders HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Origin: https://app.example.test\r\n" +
		"Connection: Upgrade\r\n" +
		"Upgrade: websocket\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: " + wsKey + "\r\n\r\n"
	if _, err := io.WriteString(conn, reqRaw); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	wsResp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	if wsResp.StatusCode != http.StatusSwitchingProtocols || wsResp.Header.Get("Sec-WebSocket-Accept") != wantAccept {
		t.Fatalf("ws upgrade failed: status=%d accept=%q want=%q", wsResp.StatusCode, wsResp.Header.Get("Sec-WebSocket-Accept"), wantAccept)
	}
	if err := rt.Publish(context.Background(), "public:orders", map[string]any{"order": "ws_ok"}); err != nil {
		t.Fatal(err)
	}
	var frameHead [2]byte
	if _, err := io.ReadFull(br, frameHead[:]); err != nil {
		t.Fatal(err)
	}
	n := int(frameHead[1] & 0x7F)
	if n == 126 {
		var ext [2]byte
		_, _ = io.ReadFull(br, ext[:])
		n = int(binary.BigEndian.Uint16(ext[:]))
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(br, payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"order":"ws_ok"`) {
		t.Fatalf("unexpected ws frame payload: %s", string(payload))
	}

	// Verify resolveRealtimePrincipal gives admin full access.
	adminReq := httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=staff:ops", nil).WithContext(
		auth.WithUser(context.Background(), &auth.User{ID: "u_admin", Role: auth.RoleAdmin, Active: true}),
	)
	rec := httptest.NewRecorder()
	_, topics, ok := app.authorizeRealtimeRequest(rec, adminReq)
	if !ok || len(topics) != 1 || topics[0] != "staff:ops" {
		t.Fatalf("admin should authorize staff:ops: ok=%v topics=%v code=%d", ok, topics, rec.Code)
	}
}
