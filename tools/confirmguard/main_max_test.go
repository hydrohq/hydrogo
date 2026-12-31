package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfirmguardScanBranchesMax(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.svelte"), []byte(`<script>api.delete('/api/v1/admin/items/1')</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ok.svelte"), []byte(`<script>if (confirmAction('Delete?')) api.delete('/x')</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "allowed.svelte"), []byte(`<script>api.delete('/x') // confirmguard:allow</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored.test.svelte"), []byte(`<script>api.delete('/x')</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "dist"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dist", "bundle.svelte"), []byte(`<script>api.delete('/x')</script>`), 0o600); err != nil {
		t.Fatal(err)
	}

	problems, err := scan(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(problems) != 1 {
		t.Fatalf("expected 1 confirmguard violation, got %v", problems)
	}
	if _, err := scan(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("expected error for missing directory")
	}
}
