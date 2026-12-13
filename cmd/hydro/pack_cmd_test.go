package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackCLIValidateAndApply(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "content-types"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "hydro-pack.yaml"), []byte("id: notes-pack\nname: Notes\nversion: 0.1.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "content-types", "notes.yaml"), []byte("id: notes\nlabel: Notes\nfields:\n  - {id: title, label: Title, kind: text}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if err := packCommand([]string{"validate", src}, &out, &errBuf); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !strings.Contains(out.String(), "notes-pack") {
		t.Fatalf("unexpected validate output: %q", out.String())
	}

	out.Reset()
	if err := packCommand([]string{"apply", "--target", dst, src}, &out, &errBuf); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "content-types", "notes.yaml")); err != nil {
		t.Fatalf("expected notes.yaml applied in target: %v", err)
	}
}
