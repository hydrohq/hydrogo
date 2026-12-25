package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateTestsWritesOneSpecPerContentTypePlusHelpers(t *testing.T) {
	dir := t.TempDir()
	typesDir := filepath.Join(dir, "content-types")
	if err := os.MkdirAll(typesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := "id: widgets\nlabel: Widgets\nfields:\n  - {id: name, label: Name, kind: text, required: true}\n"
	if err := os.WriteFile(filepath.Join(typesDir, "widgets.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "e2e", "generated")

	var stdout, stderr bytes.Buffer
	if err := run([]string{"generate", "tests", "--dir", typesDir, "--out", out}, strings.NewReader(""), &stdout, &stderr); err != nil {
		t.Fatalf("generate tests failed: %v, stderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "generated 2 file(s)") {
		t.Fatalf("unexpected output: %s", stdout.String())
	}

	helpers, err := os.ReadFile(filepath.Join(out, "content", "_helpers.ts"))
	if err != nil || !strings.Contains(string(helpers), "DO NOT EDIT") {
		t.Fatalf("helpers.ts missing or not generated: %v", err)
	}
	spec, err := os.ReadFile(filepath.Join(out, "content", "widgets.spec.ts"))
	if err != nil {
		t.Fatalf("widgets.spec.ts not written: %v", err)
	}
	if !strings.Contains(string(spec), `PATH = "/api/v1/admin/content/widgets"`) {
		t.Fatalf("spec does not target widgets: %s", spec)
	}
}

func TestGenerateTestsRejectsUnknownSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"generate", "nope"}, strings.NewReader(""), &stdout, &stderr); err == nil {
		t.Fatal("expected an error for an unknown generate subcommand")
	}
}

func TestGenerateTestsWithNoContentTypesGeneratesNothing(t *testing.T) {
	dir := t.TempDir()
	typesDir := filepath.Join(dir, "content-types")
	if err := os.MkdirAll(typesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "e2e", "generated")

	var stdout, stderr bytes.Buffer
	if err := run([]string{"generate", "tests", "--dir", typesDir, "--out", out}, strings.NewReader(""), &stdout, &stderr); err != nil {
		t.Fatalf("generate tests failed: %v, stderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "nothing generated") {
		t.Fatalf("unexpected output: %s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(out, "content")); !os.IsNotExist(err) {
		t.Fatalf("expected no output directory to be created, stat err = %v", err)
	}
}

func TestGenerateTestsUIAndCheckDrift(t *testing.T) {
	dir := t.TempDir()
	typesDir := filepath.Join(dir, "content-types")
	if err := os.MkdirAll(typesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := strings.Join([]string{
		"id: invoices",
		"label: Invoices",
		"fields:",
		"  - id: code",
		"    label: Code",
		"    kind: text",
		"    required: true",
		"    placeholder: INV-001",
		"    help: Unique invoice code",
		"  - id: status",
		"    label: Status",
		"    kind: select",
		"    options: [draft, paid]",
		"states:",
		"  field: status",
		"  initial: draft",
		"  transitions:",
		"    - {from: draft, to: paid}",
		"actions:",
		"  - id: void",
		"    label: Void",
		"    scope: record",
		"    workflow: invoice_void",
		"    style: danger",
		"    confirm:",
		"      require_text: VOID",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(typesDir, "invoices.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "e2e", "generated")

	var stdout, stderr bytes.Buffer
	if err := run([]string{"generate", "tests", "--dir", typesDir, "--out", out, "--ui"}, strings.NewReader(""), &stdout, &stderr); err != nil {
		t.Fatalf("generate tests --ui failed: %v, stderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "generated 3 file(s)") {
		t.Fatalf("unexpected output: %s", stdout.String())
	}
	uiPath := filepath.Join(out, "ui", "invoices.ui.spec.ts")
	uiSpec, err := os.ReadFile(uiPath)
	if err != nil {
		t.Fatalf("ui spec missing: %v", err)
	}
	if !strings.Contains(string(uiSpec), "DO NOT EDIT") || !strings.Contains(string(uiSpec), "Unique invoice code") || !strings.Contains(string(uiSpec), `require_text="VOID"`) {
		t.Fatalf("ui spec missing expected markers: %s", uiSpec)
	}

	// --check passes when generated files match disk.
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"generate", "tests", "--dir", typesDir, "--out", out, "--ui", "--check"}, strings.NewReader(""), &stdout, &stderr); err != nil {
		t.Fatalf("generate tests --ui --check failed on fresh output: %v, stderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "OK: 3 generated test file(s) are up to date") {
		t.Fatalf("unexpected --check output: %s", stdout.String())
	}

	// --check fails non-zero when a generated file drifts.
	if err := os.WriteFile(uiPath, append(uiSpec, []byte("\n// drifted\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	err = run([]string{"generate", "tests", "--dir", typesDir, "--out", out, "--ui", "--check"}, strings.NewReader(""), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("expected drift error from --check, got: %v", err)
	}
}
