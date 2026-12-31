package updater

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpdaterHelpersMax(t *testing.T) {
	if mode := DetectCurrentRuntime(true); mode != RuntimeCGI {
		t.Fatalf("DetectCurrentRuntime(true) = %q, want cgi", mode)
	}
	_ = DetectCurrentRuntime(false)

	if host := normalizeSiteHost("https://Example.COM:8443/path"); host != "example.com" {
		t.Fatalf("normalizeSiteHost = %q", host)
	}
	if host := normalizeSiteHost("  "); host != "" {
		t.Fatalf("normalizeSiteHost blank = %q", host)
	}
	if !sameOriginURL("https://hydrogo.dev/a", "https://hydrogo.dev/b") {
		t.Fatal("expected same origin")
	}
	if sameOriginURL("https://hydrogo.dev/a", "http://hydrogo.dev/b") {
		t.Fatal("expected different scheme to differ")
	}
	if sameOriginURL("://bad", "https://hydrogo.dev/b") {
		t.Fatal("expected invalid url to return false")
	}

	// Semver comparisons including prereleases.
	if CompareSemver("v1.2.3", "1.2.3") != 0 {
		t.Fatal("expected equal semver")
	}
	if CompareSemver("1.2.3", "1.2.4") >= 0 {
		t.Fatal("expected 1.2.3 < 1.2.4")
	}
	if CompareSemver("1.2.3-alpha.1", "1.2.3") >= 0 {
		t.Fatal("expected prerelease < release")
	}
	if CompareSemver("1.2.3-alpha.1", "1.2.3-alpha.2") >= 0 {
		t.Fatal("expected alpha.1 < alpha.2")
	}

	// fileURLToPath + atomicWriteJSON + ClearPendingMarker + LoadPolicy + copyFileAtomic.
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	if err := os.WriteFile(src, []byte("binary-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyFileAtomic(src, dst, 0o600); err != nil {
		t.Fatalf("copyFileAtomic: %v", err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "binary-payload" {
		t.Fatalf("copied data mismatch: %q err=%v", got, err)
	}
	if err := copyFileAtomic(filepath.Join(dir, "missing"), dst, 0o600); err == nil {
		t.Fatal("expected error for missing src")
	}

	absTestFile := filepath.Join(dir, "test.json")
	urlPath := filepath.ToSlash(absTestFile)
	if len(urlPath) >= 2 && urlPath[1] == ':' {
		urlPath = "/" + urlPath
	}
	fileURL := &url.URL{Scheme: "file", Path: urlPath}
	if p, err := fileURLToPath(fileURL); err != nil || filepath.Clean(p) != filepath.Clean(absTestFile) {
		t.Fatalf("fileURLToPath(%s) = %q err=%v, want %q", fileURL, p, err, absTestFile)
	}
	httpURL, _ := url.Parse("https://example.com/a")
	if _, err := fileURLToPath(httpURL); err == nil {
		t.Fatal("expected error for non-file URL")
	}

	jsonPath := filepath.Join(dir, "sub", "policy.json")
	if err := atomicWriteJSON(jsonPath, map[string]string{"a": "b"}); err != nil {
		t.Fatalf("atomicWriteJSON: %v", err)
	}
	if err := ClearPendingMarker(dir); err != nil {
		t.Fatalf("ClearPendingMarker missing marker: %v", err)
	}
	_ = LoadPolicy(filepath.Join(dir, "no-policy.json"))

	// Rollback on empty dir fails cleanly.
	if err := Rollback(filepath.Join(dir, "bin")); err == nil {
		t.Fatal("expected Rollback error without backup")
	}

	// InMaintenanceWindow overnight and same-day checks.
	now := time.Date(2026, 1, 2, 2, 30, 0, 0, time.UTC)
	if !InMaintenanceWindow(now, 1, 4) {
		t.Fatal("expected inside 1-4 window")
	}
	if InMaintenanceWindow(now, 5, 6) {
		t.Fatal("expected outside 5-6 window")
	}
	if !InMaintenanceWindow(now, 23, 3) {
		t.Fatal("expected inside overnight 23-3 window")
	}
}
