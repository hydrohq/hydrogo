package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestActionguardWorkflowsAndSHAMax(t *testing.T) {
	if !isFullSHA("0123456789abcdef0123456789abcdef01234567") {
		t.Fatal("expected valid 40-char lowercase SHA")
	}
	for _, bad := range []string{"v4", "0123456789ABCDEF0123456789ABCDEF01234567", "0123456789abcdef"} {
		if isFullSHA(bad) {
			t.Fatalf("expected invalid SHA: %q", bad)
		}
	}

	dir := t.TempDir()
	wf1 := filepath.Join(dir, "a.yml")
	if err := os.WriteFile(wf1, []byte("steps:\n  - uses: ./local\n  - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567 # v4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkWorkflows(dir); err != nil {
		t.Fatalf("expected valid workflows, got %v", err)
	}
	// Mismatched SHA for same action + version comment fails.
	wf2 := filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(wf2, []byte("steps:\n  - uses: actions/checkout@fedcba9876543210fedcba9876543210fedcba98 # v4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkWorkflows(dir); err == nil {
		t.Fatal("expected mismatched SHA error")
	}
	if err := checkWorkflows(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("expected error for missing workflow dir")
	}
}
