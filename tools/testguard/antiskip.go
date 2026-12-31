package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	goSkipPattern  = regexp.MustCompile(`\bt\.Skip(f|Now)?\(`)
	jsSkipPattern  = regexp.MustCompile(`\.(skip|only)\(|\b(xit|xdescribe|fit|fdescribe)\(`)
	goGuardMarkers = []string{
		"HYDRO_TEST_",
		"HYDRO_",
		"os.Getenv",
		"testing.Short()",
		"runtime.GOOS",
		"exec.LookPath",
		"LocateMySQLTools",
		"LocatePostgresTools",
		"ErrMySQLClientMismatch",
		"mariadb",
		"Symlink",
		"symlink",
		"EPERM",
		"EACCES",
		"net.Listen",
		"net.Dial",
		"raceDetector",
		"bypassesRLS",
		"tableCount != 0",
		"ledger",
		"SMOKE_DIALECT",
		"testguard:allow-skip",
		"terminateRuntimeProcess",
	}
)

const allowSkipMarker = "testguard:allow-skip"

func checkAntiSkip(root string) ([]string, error) {
	files, err := listAntiSkipFiles(root)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, rel := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		data, err := os.ReadFile(full) // #nosec G304 -- repo file returned by git ls-files
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read %s: %w", rel, err)
		}
		if strings.HasSuffix(rel, "_test.go") {
			problems = append(problems, scanGoSkips(rel, string(data))...)
		} else {
			problems = append(problems, scanJSSkips(rel, string(data))...)
		}
	}
	sort.Strings(problems)
	return problems, nil
}

func listAntiSkipFiles(root string) ([]string, error) {
	cmd := exec.Command("git", "ls-files", "--cached", "--others", "--exclude-standard",
		"*_test.go", "admin/src/**/*.test.ts", "admin/src/*.test.ts", "e2e/**/*.spec.ts", "e2e/*.spec.ts", "packages/client/scripts/*.mjs")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	seen := map[string]struct{}{}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		p := filepath.ToSlash(strings.TrimSpace(line))
		if p == "" || strings.Contains(p, "node_modules/") || strings.HasPrefix(p, "docs/") {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		files = append(files, p)
	}
	return files, nil
}

func scanGoSkips(rel, content string) []string {
	lines := strings.Split(content, "\n")
	var problems []string
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if !goSkipPattern.MatchString(line) {
			continue
		}
		if hasGoGuard(lines, i) {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s:%d: unguarded %s (use an env/platform/short guard or add // %s with a reason)", rel, i+1, trimmed, allowSkipMarker))
	}
	return problems
}

func hasGoGuard(lines []string, idx int) bool {
	if strings.Contains(lines[idx], allowSkipMarker) {
		return true
	}
	if idx > 0 {
		prev := strings.TrimSpace(lines[idx-1])
		if strings.HasPrefix(prev, "//") && strings.Contains(prev, allowSkipMarker) {
			return true
		}
	}
	start := idx - 8
	if start < 0 {
		start = 0
	}
	// Never bleed across function boundaries into a neighboring test.
	for j := idx - 1; j >= start; j-- {
		if strings.HasPrefix(strings.TrimSpace(lines[j]), "func ") {
			start = j
			break
		}
	}
	window := strings.Join(lines[start:idx+1], "\n")
	for _, marker := range goGuardMarkers {
		if marker == allowSkipMarker {
			continue
		}
		if strings.Contains(window, marker) {
			return true
		}
	}
	// Also allow skips inside a conditional block referencing err != nil from a Dial/Ping/LookPath check above.
	if strings.Contains(window, "err != nil") && (strings.Contains(window, "Ping") || strings.Contains(window, "available") || strings.Contains(window, "unavailable")) {
		return true
	}
	return false
}

func scanJSSkips(rel, content string) []string {
	lines := strings.Split(content, "\n")
	var problems []string
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		if !jsSkipPattern.MatchString(line) {
			continue
		}
		// Never allow .only / fit / fdescribe even with a marker.
		if strings.Contains(line, ".only(") || regexp.MustCompile(`\b(fit|fdescribe)\(`).MatchString(line) {
			problems = append(problems, fmt.Sprintf("%s:%d: focused test %q is forbidden", rel, i+1, trimmed))
			continue
		}
		if strings.Contains(line, allowSkipMarker) {
			continue
		}
		if i > 0 {
			prev := strings.TrimSpace(lines[i-1])
			if strings.HasPrefix(prev, "//") && strings.Contains(prev, allowSkipMarker) {
				continue
			}
		}
		problems = append(problems, fmt.Sprintf("%s:%d: skipped test %q is forbidden (fix, delete, or add // %s with a reason)", rel, i+1, trimmed, allowSkipMarker))
	}
	return problems
}
