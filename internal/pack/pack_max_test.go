package pack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackHelpersAndGuardsMax(t *testing.T) {
	ce := &ConflictError{Files: []string{"a.yaml", "b.yaml"}}
	if !strings.Contains(ce.Error(), "a.yaml, b.yaml") {
		t.Fatalf("unexpected ConflictError: %q", ce.Error())
	}

	if _, err := checkDirNotSymlink("   "); err == nil {
		t.Fatal("expected error for blank dir")
	}
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	if err := os.Mkdir(realDir, 0o750); err != nil {
		t.Fatal(err)
	}
	abs, err := checkDirNotSymlink(realDir)
	if err != nil || abs == "" {
		t.Fatalf("checkDirNotSymlink(real): %v", err)
	}
	linkDir := filepath.Join(dir, "link")
	if err := os.Symlink(realDir, linkDir); err == nil {
		if _, err := checkDirNotSymlink(linkDir); err == nil {
			t.Fatal("expected error for symlink dir")
		}
		if err := checkSubpathNoSymlink(dir, filepath.Join(linkDir, "x.yaml")); err == nil {
			t.Fatal("expected error for symlink subpath")
		}
	}
	if err := checkSubpathNoSymlink(realDir, filepath.Join(dir, "outside.yaml")); err == nil {
		t.Fatal("expected escape error")
	}
	if err := checkSubpathNoSymlink(realDir, filepath.Join(realDir, "future", "file.yaml")); err != nil {
		t.Fatalf("expected non-existent subpath to pass: %v", err)
	}
}
