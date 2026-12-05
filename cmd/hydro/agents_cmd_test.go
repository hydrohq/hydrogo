package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentsInitCommandLifecycle(t *testing.T) {
	dir := t.TempDir()

	var stdout, stderr bytes.Buffer
	if err := agentsCommand([]string{"init", "--dir", dir, "--preset", "commerce"}, &stdout, &stderr); err != nil {
		t.Fatalf("agents init failed: %v\nstderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Initialized 8 coding-agent file(s)") {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}

	custom := "# customized\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	if err := agentsCommand([]string{"init", "--dir", dir, "--preset", "commerce"}, &stdout, &stderr); err != nil {
		t.Fatalf("repeat agents init failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "already exist") {
		t.Fatalf("expected already-exist message, got: %s", stdout.String())
	}
	got, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if string(got) != custom {
		t.Fatalf("custom AGENTS.md was overwritten without --force: %q", got)
	}

	stdout.Reset()
	if err := agentsCommand([]string{"init", "--dir", dir, "--preset", "commerce", "--force"}, &stdout, &stderr); err != nil {
		t.Fatalf("force agents init failed: %v", err)
	}
	refreshed, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if !strings.Contains(string(refreshed), "preset: `commerce`") {
		t.Fatalf("expected AGENTS.md refreshed with commerce preset, got: %q", refreshed)
	}
}

func TestAgentsCommandUsageErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := agentsCommand(nil, &stdout, &stderr); err == nil {
		t.Fatal("expected usage error when subcommand is missing")
	}
	if err := agentsCommand([]string{"unknown"}, &stdout, &stderr); err == nil {
		t.Fatal("expected error for unknown subcommand")
	}
}
