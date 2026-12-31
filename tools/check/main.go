// Command check runs the fast local verification every change must pass:
// build, vet, formatting, repository guards and the test suite. It is the
// single entrypoint behind `make check` and the pre-push hook, and works the
// same on Linux, macOS and Windows.
//
//	go run ./tools/check            # everything
//	go run ./tools/check -short     # skip the test suite
//	go run ./tools/check -e2e       # also the browser journeys (needs Playwright's Chromium)
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type step struct {
	name string
	dir  string
	args []string
	// check inspects command output for steps that signal failure by
	// printing instead of exiting non-zero (gofmt -l).
	check func(output string) error
}

func buildSteps(short, e2e, coverage, audit, bench bool, diffBase string) []step {
	steps := []step{
		{name: "build", args: []string{"go", "build", "./..."}},
		{name: "vet", args: []string{"go", "vet", "./..."}},
		{name: "gofmt", args: []string{"gofmt", "-l", "hydrogo.go", "errors.go", "hooks.go", "routes.go", "cron.go", "runtime.go", "admin_ui.go", "hydrogo_test.go", "admin_ui_test.go", "cmd", "internal", "modules", "extension", "tools", "tests", "migrations"}, check: func(output string) error {
			if strings.TrimSpace(output) != "" {
				return fmt.Errorf("run gofmt -w on:\n%s", output)
			}
			return nil
		}},
		{name: "code shape (HTML in Go strings, file size)", args: []string{"go", "run", "./tools/codeguard"}},
		{name: "test guard (no unguarded skips or .only)", args: []string{"go", "run", "./tools/testguard", "-antiskip"}},
		{name: "admin markup sinks (raw HTML, injected markup)", args: []string{"go", "run", "./tools/htmlguard"}},
		{name: "admin confirm guard (destructive UI actions)", args: []string{"go", "run", "./tools/confirmguard"}},
		{name: "migrations", args: []string{"go", "run", "./tools/migrationguard", "-root", "migrations"}},
		{name: "code map is current", args: []string{"go", "run", "./tools/codegraph", "-check"}},
		{name: "module boundaries", args: []string{"go", "run", "./tools/moduleguard", "-root", "modules", "-allow", "modules/api", "-dependencies", "modules/dependencies.json", "-optional", "modules/payments,modules/shipping,modules/invoicing,modules/marketing,modules/messaging,modules/integrations",
			"-deny-modules-root", "internal",
		}},
	}
	if strings.TrimSpace(diffBase) != "" {
		steps = append(steps, step{name: "test guard diff (" + strings.TrimSpace(diffBase) + ")", args: []string{"go", "run", "./tools/testguard", "-diff-base", strings.TrimSpace(diffBase)}})
	}
	if !short {
		steps = append(steps, step{name: "tests", args: []string{"go", "test", "./...", "-count=1", "-timeout=10m"}},
			// The real binary against a throw-away project: the security promises and
			// the API's speed on 10,000 records. About 20 seconds, no credentials.
			step{name: "smoke (real server: security and performance)", args: []string{"go", "test", "-tags", "smoke", "./tests/smoke", "-count=1", "-timeout=10m"}},
			step{name: "side-service example", dir: "examples/side-service", args: []string{"go", "test", "./...", "-count=1"}},
			step{name: "custom-backend example", dir: "examples/custom-backend", args: []string{"go", "test", "./...", "-count=1"}},
			step{name: "plugin-template starter", dir: "examples/starters/plugin-template", args: []string{"go", "test", "./...", "-count=1"}})

		npm := "npm"
		if runtime.GOOS == "windows" {
			npm = "npm.cmd"
		}
		if _, err := exec.LookPath(npm); err == nil {
			adminTestArgs := []string{npm, "test"}
			clientTestArgs := []string{npm, "test"}
			if coverage {
				adminTestArgs = []string{npm, "run", "test:coverage"}
				clientTestArgs = []string{npm, "run", "test:coverage"}
			}
			steps = append(steps,
				step{name: "admin svelte-check", dir: "admin", args: []string{npm, "run", "check"}},
				step{name: "admin unit tests", dir: "admin", args: adminTestArgs},
				step{name: "admin build", dir: "admin", args: []string{npm, "run", "build"}},
				step{name: "client SDK contract tests", dir: "packages/client", args: clientTestArgs},
			)
			if e2e {
				steps = append(steps, e2eSteps(npm)...)
			}
		}
		if coverage {
			steps = append(steps, step{name: "Go coverage baseline ratchet", args: []string{"go", "run", "./tools/testguard", "-coverage"}})
		}
	} else if coverage {
		steps = append(steps, step{name: "Go coverage baseline ratchet", args: []string{"go", "run", "./tools/testguard", "-coverage"}})
	}

	if audit {
		steps = append(steps, auditSteps()...)
	}
	if bench {
		steps = append(steps, step{name: "benchmarks (load & concurrency suite)", args: []string{"go", "run", "./tools/bench"}})
	}
	return steps
}

func main() {
	short := flag.Bool("short", false, "skip the test suite")
	e2e := flag.Bool("e2e", false, "also run the browser journeys (needs Playwright's Chromium: npx playwright install chromium)")
	coverage := flag.Bool("coverage", false, "also enforce full-repo Go, Admin SPA, and Client SDK coverage baselines")
	diffBase := flag.String("diff-base", "", "enforce test-with-change and diff-line coverage rules against this git ref (e.g. origin/main)")
	audit := flag.Bool("audit", false, "also scan Go and npm dependencies for known vulnerabilities (needs network access)")
	bench := flag.Bool("bench", false, "also run performance and load benchmark suite")
	flag.Parse()

	steps := buildSteps(*short, *e2e, *coverage, *audit, *bench, *diffBase)

	started := time.Now()
	childEnv := resolvedTempEnv()
	for _, s := range steps {
		fmt.Printf("==> %s\n", s.name)
		cmd := exec.Command(s.args[0], s.args[1:]...) // #nosec G204 -- developer tool running the project's own checks, no shell
		cmd.Env = childEnv
		if s.dir != "" {
			cmd.Dir = s.dir
		}
		output, err := cmd.CombinedOutput()
		if err == nil && s.check != nil {
			err = s.check(string(output))
		}
		if err != nil {
			_, _ = os.Stdout.Write(output)
			fmt.Fprintf(os.Stderr, "FAIL: %s: %v\n", s.name, err)
			os.Exit(1)
		}
	}
	fmt.Printf("PASS: all checks passed in %s\n", time.Since(started).Round(time.Second))
}

// resolvedTempEnv points TMPDIR at its symlink-free path. Several packages
// refuse any symlinked path component on purpose (internal/pathguard), and on
// macOS the default temp dir lives under /var, a symlink to /private/var, so
// their tests would otherwise fail there for a reason that has nothing to do
// with the code under test.
func resolvedTempEnv() []string {
	env := os.Environ()
	dir, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil || dir == os.TempDir() {
		return env
	}
	return append(env, "TMPDIR="+dir)
}

// auditSteps scans for known vulnerabilities. It needs network access to the
// Go vulnerability database and the npm registry, so it is opt-in (-audit);
// the scheduled security workflow runs the same commands.
func auditSteps() []step {
	steps := []step{{name: "govulncheck", args: []string{"go", "run", "golang.org/x/vuln/cmd/govulncheck@v1.8.0", "./..."}}}
	npm := "npm"
	if runtime.GOOS == "windows" {
		npm = "npm.cmd"
	}
	if _, err := exec.LookPath(npm); err != nil {
		return steps
	}
	for _, dir := range []string{"admin", "e2e", "packages/client"} {
		steps = append(steps, step{name: "npm audit " + dir, dir: dir, args: []string{npm, "audit", "--omit=dev", "--audit-level=high"}})
	}
	return steps
}

// e2eSteps runs the browser journeys in e2e/journeys: real Chromium against a
// real server and the CRM starter, started and stopped by the suite itself.
func e2eSteps(npm string) []step {
	var steps []step
	if _, err := os.Stat("e2e/node_modules"); err != nil {
		steps = append(steps, step{name: "e2e install", dir: "e2e", args: []string{npm, "ci"}})
	}
	return append(steps, step{name: "e2e browser journeys", dir: "e2e", args: []string{npm, "run", "journeys"}})
}
