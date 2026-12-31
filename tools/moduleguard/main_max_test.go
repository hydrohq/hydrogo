package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModuleguardReadDependenciesAndChecksMax(t *testing.T) {
	dir := t.TempDir()
	depPath := filepath.Join(dir, "deps.json")
	if err := os.WriteFile(depPath, []byte(`{"modules/a":["modules/b"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	deps, err := readDependencies(depPath)
	if err != nil {
		t.Fatalf("readDependencies: %v", err)
	}
	if !deps["modules/a"]["modules/b"] {
		t.Fatalf("expected modules/a -> modules/b, got %+v", deps)
	}

	dupPath := filepath.Join(dir, "dup.json")
	if err := os.WriteFile(dupPath, []byte(`{"modules/a":["modules/b","modules/b"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDependencies(dupPath); err == nil {
		t.Fatal("expected error for duplicate dependency")
	}
	badJSON := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badJSON, []byte(`{invalid`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDependencies(badJSON); err == nil {
		t.Fatal("expected error for invalid json")
	}
	if _, err := readDependencies(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected error for missing file")
	}

	// Verify cycle detection.
	cycles := dependencyCycles(map[string][]string{
		"modules/a": {"modules/b"},
		"modules/b": {"modules/a"},
	})
	if len(cycles) == 0 {
		t.Fatal("expected cycle violation")
	}
}
