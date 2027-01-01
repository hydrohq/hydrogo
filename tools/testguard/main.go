// Command testguard enforces HydroGo's permanent test-with-feature and
// coverage-ratchet rules across Go, Admin SPA, Client SDK, and E2E suites.
//
//	go run ./tools/testguard -antiskip
//	go run ./tools/testguard -coverage
//	go run ./tools/testguard -coverage -update
//	go run ./tools/testguard -diff-base origin/main
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultBaselinePath = "tools/testguard/coverage-baseline.json"
	defaultMinNewPkg    = 85.0
	defaultDiffMinCover = 90.0
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("testguard", flag.ContinueOnError)
	runAntiSkip := fs.Bool("antiskip", false, "reject unguarded skips and .only/disabled tests across Go, Admin, E2E, and Client suites")
	runCoverage := fs.Bool("coverage", false, "enforce per-package Go coverage baseline ratchet across all production packages")
	update := fs.Bool("update", false, "update coverage baseline JSON from current measurements (refuses decreases unless -allow-decrease)")
	allowDecrease := fs.Bool("allow-decrease", false, "allow -update to lower existing coverage baseline entries")
	baselinePath := fs.String("baseline", defaultBaselinePath, "path to Go coverage baseline JSON")
	diffBase := fs.String("diff-base", "", "git ref to enforce test-with-change and diff-line coverage rules against")
	minNewPkg := fs.Float64("min-new-pkg", defaultMinNewPkg, "minimum statement coverage for Go packages not yet in baseline")
	diffMinCover := fs.Float64("diff-min-cover", defaultDiffMinCover, "minimum statement coverage for newly added executable Go lines in diff")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if !*runAntiSkip && !*runCoverage && strings.TrimSpace(*diffBase) == "" {
		*runAntiSkip = true
	}

	var problems []string
	if *runAntiSkip {
		p, err := checkAntiSkip(".")
		if err != nil {
			fmt.Fprintln(os.Stderr, "testguard:", err)
			return 1
		}
		problems = append(problems, p...)
		if len(p) == 0 {
			fmt.Println("testguard antiskip: OK")
		}
	}

	if strings.TrimSpace(*diffBase) != "" {
		p, err := checkDiff(".", strings.TrimSpace(*diffBase), *diffMinCover)
		if err != nil {
			fmt.Fprintln(os.Stderr, "testguard:", err)
			return 1
		}
		problems = append(problems, p...)
		if len(p) == 0 {
			fmt.Printf("testguard diff (%s): OK\n", strings.TrimSpace(*diffBase))
		}
	}

	if *runCoverage {
		p, err := checkCoverage(".", *baselinePath, *minNewPkg, *update, *allowDecrease)
		if err != nil {
			fmt.Fprintln(os.Stderr, "testguard:", err)
			return 1
		}
		problems = append(problems, p...)
		if len(p) == 0 {
			fmt.Println("testguard coverage: OK")
		}
	}

	if len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintln(os.Stderr, "testguard:", problem)
		}
		return 1
	}
	return 0
}

func resolvedTempEnv() []string {
	raw := os.Environ()
	env := make([]string, 0, len(raw)+1)
	for _, entry := range raw {
		if strings.HasPrefix(entry, "HYDRO_TEST_POSTGRES_URL=") ||
			strings.HasPrefix(entry, "HYDRO_TEST_MYSQL_URL=") ||
			strings.HasPrefix(entry, "HYDRO_TEST_REDIS_URL=") ||
			strings.HasPrefix(entry, "HYDRO_TEST_POSTGRES_DSN=") ||
			strings.HasPrefix(entry, "HYDRO_TEST_S3_ENDPOINT=") {
			continue
		}
		env = append(env, entry)
	}
	dir, err := filepath.EvalSymlinks(os.TempDir())
	if err == nil && dir != "" && dir != os.TempDir() {
		env = append(env, "TMPDIR="+dir)
	}
	return env
}
