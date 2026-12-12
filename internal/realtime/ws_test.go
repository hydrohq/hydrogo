package realtime

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func dialTestWebSocket(t *testing.T, baseURL, path, origin string) (net.Conn, *bufio.Reader) {
	t.Helper()
	addr := strings.TrimPrefix(baseURL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	var rawKey [16]byte
	_, _ = rand.Read(rawKey[:])
	key := base64.StdEncoding.EncodeToString(rawKey[:])
	wantAccept := computeWebSocketAccept(key)

	req := "GET " + path + " HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Connection: Upgrade\r\n" +
		"Upgrade: websocket\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\n"
	if origin != "" {
		req += "Origin: " + origin + "\r\n"
	}
	req += "\r\n"

	if _, err := io.WriteString(conn, req); err != nil {
		t.Fatal(err)
	}

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake status = %d, want 101", resp.StatusCode)
	}
	if got := resp.Header.Get("Sec-WebSocket-Accept"); got != wantAccept {
		t.Fatalf("Sec-WebSocket-Accept = %q, want %q", got, wantAccept)
	}
	return conn, br
}

func readServerWSFrame(t *testing.T, br *bufio.Reader) (byte, []byte) {
	t.Helper()
	var head [2]byte
	if _, err := io.ReadFull(br, head[:]); err != nil {
		t.Fatalf("read ws header: %v", err)
	}
	opcode := head[0] & 0x0F
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			t.Fatal(err)
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			t.Fatal(err)
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	payload := make([]byte, int(length))
	if _, err := io.ReadFull(br, payload); err != nil {
		t.Fatalf("read ws payload: %v", err)
	}
	return opcode, payload
}

func writeMaskedClientWSFrame(t *testing.T, conn net.Conn, opcode byte, payload []byte) {
	t.Helper()
	if len(payload) > 125 {
		t.Fatal("test helper supports payload <= 125")
	}
	mask := [4]byte{0x12, 0x34, 0x56, 0x78}
	buf := make([]byte, 0, 6+len(payload))
	buf = append(buf, 0x80|opcode, 0x80|byte(len(payload)), mask[0], mask[1], mask[2], mask[3])
	for i, b := range payload {
		buf = append(buf, b^mask[i%4])
	}
	if _, err := conn.Write(buf); err != nil {
		t.Fatal(err)
	}
}

func TestWebSocketHandshakeEventsPingAndCSWSHDefense(t *testing.T) {
	hub := &Hub{}
	ctx := context.Background()

	if err := hub.Publish(ctx, Event{ID: "ws_1", Topic: "public:chat", Time: time.Now().UTC(), Data: json.RawMessage(`{"msg":"old"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := hub.Publish(ctx, Event{ID: "ws_2", Topic: "public:chat", Time: time.Now().UTC(), Data: json.RawMessage(`{"msg":"missed"}`)}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		topics, err := ParseChannelsParam(r.URL.Query().Get("channels"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ServeAuthorizedWebSocket(w, r, hub, "", topics, []string{"https://allowed.example.test"})
	}))
	defer srv.Close()

	// Foreign origin must be rejected with 403 before upgrade.
	foreignReq, _ := http.NewRequest(http.MethodGet, srv.URL+"?channels=public:chat", nil)
	foreignReq.Header.Set("Connection", "Upgrade")
	foreignReq.Header.Set("Upgrade", "websocket")
	foreignReq.Header.Set("Sec-WebSocket-Version", "13")
	foreignReq.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	foreignReq.Header.Set("Origin", "https://evil.attacker.test")
	foreignResp, err := srv.Client().Do(foreignReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = foreignResp.Body.Close()
	if foreignResp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d, want 403", foreignResp.StatusCode)
	}

	// Same-host / allowed origin connects cleanly and replays events after ws_1.
	conn, br := dialTestWebSocket(t, srv.URL, "/?channels=public:chat&last_event_id=ws_1", "https://allowed.example.test")
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	op, replayPayload := readServerWSFrame(t, br)
	if op != wsOpText || !strings.Contains(string(replayPayload), `"id":"ws_2"`) {
		t.Fatalf("expected replayed ws_2 frame, got op=%d payload=%s", op, string(replayPayload))
	}

	// Live published event arrives immediately.
	if err := hub.Publish(ctx, Event{ID: "ws_3", Topic: "public:chat", Time: time.Now().UTC(), Data: json.RawMessage(`{"msg":"live"}`)}); err != nil {
		t.Fatal(err)
	}
	op, livePayload := readServerWSFrame(t, br)
	if op != wsOpText || !strings.Contains(string(livePayload), `"id":"ws_3"`) {
		t.Fatalf("expected live ws_3 frame, got op=%d payload=%s", op, string(livePayload))
	}

	// Client Ping triggers server Pong.
	writeMaskedClientWSFrame(t, conn, wsOpPing, []byte("hi"))
	op, pongPayload := readServerWSFrame(t, br)
	if op != wsOpPong || string(pongPayload) != "hi" {
		t.Fatalf("expected pong \"hi\", got op=%d payload=%q", op, string(pongPayload))
	}

	// Clean close shuts down server loop promptly.
	writeMaskedClientWSFrame(t, conn, wsOpClose, nil)
	op, _ = readServerWSFrame(t, br)
	if op != wsOpClose {
		t.Fatalf("expected close frame ack, got op=%d", op)
	}
}

func TestWebSocketHandshakeRejectionsAndExtendedFrames(t *testing.T) {
	hub := &Hub{}

	// Nil hub -> 503
	rec := httptest.NewRecorder()
	ServeAuthorizedWebSocket(rec, httptest.NewRequest(http.MethodGet, "/", nil), nil, "", []string{"public:chat"}, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil hub status = %d, want 503", rec.Code)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeAuthorizedWebSocket(w, r, hub, "", []string{"public:big"}, nil)
	}))
	defer srv.Close()

	// Invalid handshake cases (missing upgrade, wrong version, missing key) -> 400
	for name, setup := range map[string]func(*http.Request){
		"missing upgrade": func(r *http.Request) { r.Header.Set("Connection", "keep-alive") },
		"wrong version": func(r *http.Request) {
			r.Header.Set("Connection", "Upgrade")
			r.Header.Set("Upgrade", "websocket")
			r.Header.Set("Sec-WebSocket-Version", "12")
		},
		"missing key": func(r *http.Request) {
			r.Header.Set("Connection", "Upgrade")
			r.Header.Set("Upgrade", "websocket")
			r.Header.Set("Sec-WebSocket-Version", "13")
		},
	} {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
			setup(req)
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want 400", name, resp.StatusCode)
			}
		})
	}

	// Same-host origin must be allowed even without explicit allowlist; extended >125-byte frame uses 16-bit header.
	conn, br := dialTestWebSocket(t, srv.URL, "/", srv.URL)
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	largeMsg := strings.Repeat("h", 300)
	if err := hub.Publish(context.Background(), Event{
		ID:    "big_1",
		Topic: "public:big",
		Time:  time.Now().UTC(),
		Data:  json.RawMessage(fmt.Sprintf(`{"text":%q}`, largeMsg)),
	}); err != nil {
		t.Fatal(err)
	}
	op, payload := readServerWSFrame(t, br)
	if op != wsOpText || !strings.Contains(string(payload), largeMsg) {
		t.Fatalf("expected 300-byte payload intact, got op=%d len=%d", op, len(payload))
	}

	// Unmasked client frame violates RFC 6455 and terminates connection cleanly.
	_, _ = conn.Write([]byte{0x81, 0x02, 'h', 'i'})
	op, _ = readServerWSFrame(t, br)
	if op != wsOpClose {
		t.Fatalf("expected close after unmasked client frame, got op=%d", op)
	}
}

func TestRealtimeConcurrentSubscribersNoLeaks(t *testing.T) {
	hub := &Hub{}
	mux := http.NewServeMux()
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		ServeAuthorizedSSE(w, r, hub, "", []string{"public:stream"})
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		ServeAuthorizedWebSocket(w, r, hub, "", []string{"public:stream"}, nil)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var wg sync.WaitGroup
	// Spawn 4 SSE and 4 WS clients concurrently.
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/sse", nil)
			resp, err := srv.Client().Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, _ := dialTestWebSocket(t, srv.URL, "/ws", "")
			_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			time.Sleep(120 * time.Millisecond)
			writeMaskedClientWSFrame(t, conn, wsOpClose, nil)
		}()
	}

	// Concurrently publish 40 events while subscribers churn.
	for i := 0; i < 40; i++ {
		_ = hub.Publish(context.Background(), Event{
			ID:    fmt.Sprintf("conc_%d", i),
			Topic: "public:stream",
			Time:  time.Now().UTC(),
			Data:  json.RawMessage(`{"ok":true}`),
		})
		time.Sleep(2 * time.Millisecond)
	}
	wg.Wait()

	deadline := time.Now().Add(2 * time.Second)
	for hub.SubscriberCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if got := hub.SubscriberCount(); got != 0 {
		t.Fatalf("expected 0 remaining subscribers after disconnect, got %d", got)
	}
}
