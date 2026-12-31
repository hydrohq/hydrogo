package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHTMLGuardScanAndSourceFilesMax(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o750); err != nil {
		t.Fatal(err)
	}
	// Ignored inside node_modules.
	if err := os.WriteFile(filepath.Join(dir, "node_modules", "bad.js"), []byte(`el.innerHTML = x;`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "safe.svelte"), []byte(`<p>{text}</p>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "allowed.ts"), []byte("el.innerHTML = x; // htmlguard:allow\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.svelte"), []byte("{@html raw}\nel.innerHTML = \"\";\nel.outerHTML = user;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Non-code file ignored.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(`{@html raw}`), 0o600); err != nil {
		t.Fatal(err)
	}

	files, err := sourceFiles(dir)
	if err != nil {
		t.Fatalf("sourceFiles: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("expected 3 source files, got %v", files)
	}
	problems, err := scan(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(problems) != 2 {
		t.Fatalf("expected 2 problems ({@html} and outerHTML), got %v", problems)
	}
	if _, err := scan(filepath.Join(dir, "does-not-exist")); err == nil {
		t.Fatal("expected error for missing directory")
	}
}
