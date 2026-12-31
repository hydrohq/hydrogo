package server

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type stubHijackWriter struct {
	*httptest.ResponseRecorder
	flushed  bool
	hijacked bool
}

func (s *stubHijackWriter) Flush() { s.flushed = true }
func (s *stubHijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	s.hijacked = true
	return nil, nil, nil
}

func TestServerResponseWrappersAndPurgeMax(t *testing.T) {
	// PurgeStaticDiskCache empty and populated.
	if err := PurgeStaticDiskCache(""); err != nil {
		t.Fatalf("PurgeStaticDiskCache empty: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "static-cache")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("cached"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := PurgeStaticDiskCache(dir); err != nil {
		t.Fatalf("PurgeStaticDiskCache dir: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected dir removed, err=%v", err)
	}

	// publicErrorWriter Unwrap, capturing WriteHeader, Write, Flush, Hijack.
	base := &stubHijackWriter{ResponseRecorder: httptest.NewRecorder()}
	pew := &publicErrorWriter{ResponseWriter: base}
	if pew.Unwrap() != base {
		t.Fatal("publicErrorWriter.Unwrap mismatch")
	}
	pew.WriteHeader(http.StatusNotFound)
	if _, err := pew.Write([]byte("not found")); err != nil {
		t.Fatalf("pew.Write: %v", err)
	}
	pew.Flush()
	if !base.flushed || pew.capturing {
		t.Fatalf("expected Flush to release capture: flushed=%v capturing=%v", base.flushed, pew.capturing)
	}
	if _, _, err := pew.Hijack(); err != nil || !base.hijacked {
		t.Fatalf("pew.Hijack failed: err=%v hijacked=%v", err, base.hijacked)
	}
	if _, err := pew.Write([]byte("x")); err != http.ErrHijacked {
		t.Fatalf("expected ErrHijacked, got %v", err)
	}
	pew.Flush()
	pew.WriteHeader(http.StatusOK)
}
