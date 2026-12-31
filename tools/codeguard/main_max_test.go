package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeguardMeasureReadWriteAndVendorMax(t *testing.T) {
	dir := t.TempDir()
	goFile := filepath.Join(dir, "sample.go")
	src := "package sample\n\nfunc render() string { return \"<div>hi</div>\" }\n"
	if err := os.WriteFile(goFile, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	longFile := filepath.Join(dir, "long.go")
	longSrc := "package sample\n" + strings.Repeat("// line\n", maxLines+5)
	if err := os.WriteFile(longFile, []byte(longSrc), 0o600); err != nil {
		t.Fatal(err)
	}

	measured, err := measure([]string{goFile, longFile})
	if err != nil {
		t.Fatalf("measure: %v", err)
	}
	if measured[goFile].HTMLStrings != 1 {
		t.Fatalf("expected 1 HTML string, got %+v", measured[goFile])
	}
	if measured[longFile].Lines <= maxLines {
		t.Fatalf("expected line overflow, got %+v", measured[longFile])
	}

	bp := filepath.Join(dir, "baseline.json")
	if err := write(bp, measured); err != nil {
		t.Fatalf("write baseline: %v", err)
	}
	loaded, err := read(bp)
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	if len(loaded) != 2 || loaded[goFile].HTMLStrings != 1 {
		t.Fatalf("loaded baseline mismatch: %+v", loaded)
	}
	if _, err := read(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected error reading missing baseline")
	}

	// checkCoreVendorDecoupling only flags modules/ and internal/.
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	modDir := filepath.Join(dir, "modules", "bad")
	if err := os.MkdirAll(modDir, 0o750); err != nil {
		t.Fatal(err)
	}
	badPath := "modules/bad/vendor.go"
	badDomain := "pay" + "tr.com"
	if err := os.WriteFile(badPath, []byte(`package bad; const u = "https://`+badDomain+`"`), 0o600); err != nil {
		t.Fatal(err)
	}
	violations := checkCoreVendorDecoupling([]string{badPath, "starters/ok.go"})
	if len(violations) != 1 {
		t.Fatalf("expected 1 vendor decoupling violation, got %v", violations)
	}
}
