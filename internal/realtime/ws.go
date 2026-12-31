package realtime

import (
	"bufio"
	"crypto/sha1" // #nosec G401 G505 -- SHA-1 is required by RFC 6455 section 4.2.2
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	wsMagicGUID          = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	wsMaxClientFrameSize = 4096
	wsWriteTimeout       = 10 * time.Second
	wsPingInterval       = 25 * time.Second
	wsReadTimeout        = 2*wsPingInterval + wsWriteTimeout

	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA
)

// ServeAuthorizedWebSocket upgrades r to an RFC 6455 WebSocket connection and
// streams live events for pre-authorized tenantID and topics.
func ServeAuthorizedWebSocket(w http.ResponseWriter, r *http.Request, hub *Hub, tenantID string, topics, allowedOrigins []string) {
	ServeAuthorizedWebSocketFiltered(w, r, hub, tenantID, topics, allowedOrigins, nil)
}

// ServeAuthorizedWebSocketFiltered upgrades r to an RFC 6455 WebSocket connection
// and streams events allowed by allowEvent (when non-nil) for both replay and
// live messages.
func ServeAuthorizedWebSocketFiltered(w http.ResponseWriter, r *http.Request, hub *Hub, tenantID string, topics, allowedOrigins []string, allowEvent func(Event) bool) {
	if hub == nil {
		http.Error(w, "realtime unavailable", http.StatusServiceUnavailable)
		return
	}
	if !isWebSocketHandshake(r) {
		http.Error(w, "expected websocket upgrade", http.StatusBadRequest)
		return
	}
	if !wsOriginAllowed(r, allowedOrigins) {
		http.Error(w, "websocket origin forbidden", http.StatusForbidden)
		return
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		http.Error(w, "missing Sec-WebSocket-Key", http.StatusBadRequest)
		return
	}

	sub, err := hub.SubscribeStream(tenantID, topics)
	if err != nil {
		http.Error(w, "subscription unavailable", http.StatusServiceUnavailable)
		return
	}
	defer sub.Close()

	controller := http.NewResponseController(w)
	conn, rw, err := controller.Hijack()
	if err != nil {
		http.Error(w, "websocket hijack unavailable", http.StatusInternalServerError)
		return
	}
	defer conn.Close()

	accept := computeWebSocketAccept(key)
	protoHeader := ""
	for _, raw := range strings.Split(r.Header.Get("Sec-WebSocket-Protocol"), ",") {
		if strings.TrimSpace(raw) == "hydrogo.realtime.v1" {
			protoHeader = "Sec-WebSocket-Protocol: hydrogo.realtime.v1\r\n"
			break
		}
	}
	handshake := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		protoHeader +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"

	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
	if _, err := rw.WriteString(handshake); err != nil {
		return
	}
	if err := rw.Flush(); err != nil {
		return
	}

	if lastEventID := strings.TrimSpace(r.URL.Query().Get("last_event_id")); lastEventID != "" {
		for _, event := range hub.EventsSince(tenantID, topics, lastEventID) {
			if allowEvent != nil && !allowEvent(event) {
				continue
			}
			if !writeWebSocketEvent(conn, event) {
				return
			}
		}
	}

	type incomingControl struct {
		opcode  byte
		payload []byte
	}
	ctrlCh := make(chan incomingControl, 4)
	done := make(chan struct{})
	defer close(done)
	readDone := make(chan struct{})

	go func() {
		defer close(readDone)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
			opcode, payload, err := readClientFrame(rw.Reader)
			if err != nil {
				return
			}
			switch opcode {
			case wsOpClose:
				return
			case wsOpPing:
				select {
				case ctrlCh <- incomingControl{opcode: wsOpPong, payload: payload}:
				case <-done:
					return
				}
			}
		}
	}()

	ticker := time.NewTicker(wsPingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			_ = writeWebSocketFrame(conn, wsOpClose, nil)
			return
		case <-readDone:
			_ = writeWebSocketFrame(conn, wsOpClose, nil)
			return
		case ctrl := <-ctrlCh:
			if err := writeWebSocketFrame(conn, ctrl.opcode, ctrl.payload); err != nil {
				return
			}
		case event, ok := <-sub.C:
			if !ok {
				_ = writeWebSocketFrame(conn, wsOpClose, nil)
				return
			}
			if allowEvent != nil && !allowEvent(event) {
				continue
			}
			if !writeWebSocketEvent(conn, event) {
				return
			}
		case <-ticker.C:
			if err := writeWebSocketFrame(conn, wsOpPing, []byte("ping")); err != nil {
				return
			}
		}
	}
}

func isWebSocketHandshake(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet {
		return false
	}
	if !headerContainsToken(r.Header.Get("Connection"), "upgrade") {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return false
	}
	return strings.TrimSpace(r.Header.Get("Sec-WebSocket-Version")) == "13"
}

func headerContainsToken(headerVal, token string) bool {
	for _, part := range strings.Split(headerVal, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func wsOriginAllowed(r *http.Request, allowedOrigins []string) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsedOrigin, err := url.Parse(origin)
	if err != nil || parsedOrigin.Host == "" {
		return false
	}
	if strings.EqualFold(parsedOrigin.Host, strings.TrimSpace(r.Host)) {
		if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
			return strings.EqualFold(parsedOrigin.Scheme, "https")
		}
		return true
	}
	normalized := strings.TrimRight(strings.ToLower(parsedOrigin.Scheme+"://"+parsedOrigin.Host), "/")
	for _, allowed := range allowedOrigins {
		trimmed := strings.TrimRight(strings.ToLower(strings.TrimSpace(allowed)), "/")
		if trimmed != "" && trimmed == normalized {
			return true
		}
	}
	return false
}

func computeWebSocketAccept(key string) string {
	// #nosec G401 G505 -- SHA-1 is required by RFC 6455 section 4.2.2
	h := sha1.New()
	_, _ = h.Write([]byte(key + wsMagicGUID))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func writeWebSocketEvent(conn net.Conn, event Event) bool {
	payload, err := json.Marshal(event)
	if err != nil {
		return true
	}
	return writeWebSocketFrame(conn, wsOpText, payload) == nil
}

func writeWebSocketFrame(conn net.Conn, opcode byte, payload []byte) error {
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	n := len(payload)
	var header [10]byte
	header[0] = 0x80 | (opcode & 0x0F)
	hlen := 2
	switch {
	case n <= 125:
		header[1] = byte(n)
	case n <= 65535:
		header[1] = 126
		binary.BigEndian.PutUint16(header[2:4], uint16(n))
		hlen = 4
	default:
		header[1] = 127
		binary.BigEndian.PutUint64(header[2:10], uint64(n))
		hlen = 10
	}
	if _, err := conn.Write(header[:hlen]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := conn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func readClientFrame(r *bufio.Reader) (byte, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	fin := (head[0] & 0x80) != 0
	opcode := head[0] & 0x0F
	masked := (head[1] & 0x80) != 0
	if !masked {
		return 0, nil, errors.New("unmasked client websocket frame")
	}
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if opcode >= 0x8 && (!fin || length > 125) {
		return 0, nil, errors.New("invalid websocket control frame")
	}
	if length > wsMaxClientFrameSize {
		return 0, nil, errors.New("websocket client frame too large")
	}
	var maskKey [4]byte
	if _, err := io.ReadFull(r, maskKey[:]); err != nil {
		return 0, nil, err
	}
	payload := make([]byte, int(length))
	if length > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, nil, err
		}
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}
	return opcode, payload, nil
}
