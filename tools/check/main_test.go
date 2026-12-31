package main

import (
	"slices"
	"strings"
	"testing"
)

func TestBuildStepsIncludesCoverageAndDiffBase(t *testing.T) {
	steps := buildSteps(false, true, true, true, true, "origin/main")
	names := make([]string, 0, len(steps))
	for _, s := range steps {
		names = append(names, s.name)
	}
	for _, want := range []string{
		"test guard (no unguarded skips or .only)",
		"test guard diff (origin/main)",
		"client SDK contract tests",
		"Go coverage baseline ratchet",
		"govulncheck",
		"benchmarks (load & concurrency suite)",
	} {
		if !slices.Contains(names, want) {
			t.Fatalf("missing step %q in %v", want, names)
		}
	}
	for _, s := range steps {
		if s.name == "admin unit tests" && !slices.Contains(s.args, "test:coverage") {
			t.Fatalf("expected admin unit tests to use test:coverage, got %v", s.args)
		}
		if s.name == "client SDK contract tests" && !slices.Contains(s.args, "test:coverage") {
			t.Fatalf("expected client SDK tests to use test:coverage, got %v", s.args)
		}
	}
}

func TestBuildStepsShortWithCoverage(t *testing.T) {
	steps := buildSteps(true, false, true, false, false, "")
	hasTests := false
	hasRatchet := false
	for _, s := range steps {
		if s.name == "tests" {
			hasTests = true
		}
		if s.name == "Go coverage baseline ratchet" {
			hasRatchet = true
		}
	}
	if hasTests {
		t.Fatal("short mode must skip full test suite")
	}
	if !hasRatchet {
		t.Fatal("short + coverage must still include Go coverage baseline ratchet")
	}
}

func TestResolvedTempEnvAndAuditSteps(t *testing.T) {
	env := resolvedTempEnv()
	if len(env) == 0 {
		t.Fatal("expected non-empty environment")
	}
	steps := auditSteps()
	if len(steps) == 0 || !strings.Contains(steps[0].name, "govulncheck") {
		t.Fatalf("unexpected auditSteps: %+v", steps)
	}
}
