package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAvailableBytesAndQuotaGuardMax(t *testing.T) {
	dir := t.TempDir()
	free, err := AvailableBytes(dir)
	if err != nil {
		t.Fatalf("AvailableBytes(%q): %v", dir, err)
	}
	if free == 0 {
		t.Fatalf("expected positive free bytes for %q", dir)
	}
	if _, err := AvailableBytes(filepath.Join(dir, "missing-dir")); err == nil {
		t.Fatal("expected error for missing directory")
	}

	// Nil probe falls back to AvailableBytes.
	q := QuotaGuard{MinFreeBytes: 1}
	if err := q.Check(dir, 0); err != nil {
		t.Fatalf("expected nil probe Check to pass: %v", err)
	}
	if err := q.Check("   ", 1); err == nil {
		t.Fatal("expected error for blank path")
	}
	if err := q.Check(dir, -1); err == nil {
		t.Fatal("expected error for negative write estimate")
	}
	probeErr := errors.New("statfs failed")
	if err := (QuotaGuard{MinFreeBytes: 10, Probe: func(string) (uint64, error) { return 0, probeErr }}).Check(dir, 1); !errors.Is(err, probeErr) {
		t.Fatalf("expected probe error, got %v", err)
	}
	if err := (QuotaGuard{MinFreeBytes: 100, Probe: func(string) (uint64, error) { return 100, nil }}).Check(dir, 1); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded, got %v", err)
	}
}

func TestSweepStaleFilesMax(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	old := now.Add(-48 * time.Hour)

	if _, err := SweepStaleFiles(context.Background(), "", MinimumStaleAge, now); err == nil {
		t.Fatal("expected error for empty root")
	}
	if _, err := SweepStaleFiles(context.Background(), dir, time.Hour, now); err == nil {
		t.Fatal("expected error for maxAge below minimum")
	}
	if removed, err := SweepStaleFiles(context.Background(), filepath.Join(dir, "nonexistent"), MinimumStaleAge, now); err != nil || removed != 0 {
		t.Fatalf("expected (0, nil) for missing root, got (%d, %v)", removed, err)
	}

	oldFile := filepath.Join(dir, "upload-old.tmp")
	freshFile := filepath.Join(dir, "metadata-clean-fresh.tmp")
	keepFile := filepath.Join(dir, "user.jpg")
	if err := os.WriteFile(oldFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(oldFile, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshFile, []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keepFile, []byte("z"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(keepFile, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "upload-dir"), 0o750); err != nil {
		t.Fatal(err)
	}
	// Best-effort symlink check: Windows runners without Developer Mode deny os.Symlink.
	_ = os.Symlink(keepFile, filepath.Join(dir, "upload-link.tmp"))

	// Canceled context stops sweep cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SweepStaleFiles(ctx, dir, MinimumStaleAge, now); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	removed, err := SweepStaleFiles(context.Background(), dir, MinimumStaleAge, now)
	if err != nil {
		t.Fatalf("SweepStaleFiles: %v", err)
	}
	if removed != 1 {
		t.Fatalf("expected 1 removed file, got %d", removed)
	}
	if _, err := os.Stat(oldFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected old file removed, err=%v", err)
	}
	if _, err := os.Stat(freshFile); err != nil {
		t.Fatalf("expected fresh file kept: %v", err)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("expected unrelated file kept: %v", err)
	}
}
