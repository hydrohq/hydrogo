package realtime

import (
	"bufio"
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWSOriginSchemeCheckOnHTTPS(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "https://app.example.com/api/v1/realtime/ws", nil)
	req.Host = "app.example.com"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("Origin", "http://app.example.com")
	if wsOriginAllowed(req, nil) {
		t.Fatal("expected http origin to be rejected on https request")
	}
	req.Header.Set("Origin", "https://app.example.com")
	if !wsOriginAllowed(req, nil) {
		t.Fatal("expected https origin to be allowed on https request")
	}
}

func TestReadClientFrameRejectsOversizedControlFrame(t *testing.T) {
	// Masked Ping (FIN=1, opcode=9, len=126 -> extended 16-bit length=200)
	buf := bytes.NewBuffer([]byte{0x89, 0x80 | 126, 0x00, 200, 0, 0, 0, 0})
	if _, _, err := readClientFrame(bufio.NewReader(buf)); err == nil {
		t.Fatal("expected error for oversized control frame (>125 bytes)")
	}
	// Unfragmented check: FIN=0, opcode=9, len=1
	buf2 := bytes.NewBuffer([]byte{0x09, 0x81, 0, 0, 0, 0, 'x'})
	if _, _, err := readClientFrame(bufio.NewReader(buf2)); err == nil {
		t.Fatal("expected error for fragmented control frame (FIN=0)")
	}
}
