package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	hunkHeaderRe = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)
	coverLineRe  = regexp.MustCompile(`^(.+):(\d+)\.\d+,(\d+)\.\d+\s+\d+\s+(\d+)$`)
)

type diffEntry struct {
	status string
	path   string
}

type coverBlock struct {
	file      string
	startLine int
	endLine   int
	count     int
}

func checkDiff(root, baseRef string, minCover float64) ([]string, error) {
	entries, err := gitChangedEntries(root, baseRef)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}

	var problems []string
	goProdByPkg := map[string][]string{}
	goTestPkgs := map[string]bool{}
	hasCrossCuttingGoTests := false

	adminProd := []diffEntry{}
	adminTestFiles := map[string]bool{}
	adminTestDirs := map[string]bool{}
	hasE2ETestChange := false

	clientProd := []string{}
	hasClientTestChange := false

	for _, e := range entries {
		p := filepath.ToSlash(e.path)
		switch {
		case strings.HasPrefix(p, "tests/contract/") && strings.HasSuffix(p, "_test.go"),
			strings.HasPrefix(p, "tests/smoke/") && strings.HasSuffix(p, "_test.go"):
			hasCrossCuttingGoTests = true
		case strings.HasPrefix(p, "e2e/") && strings.HasSuffix(p, ".spec.ts"):
			hasE2ETestChange = true
		case strings.HasPrefix(p, "packages/client/scripts/") || strings.HasPrefix(p, "packages/client/test/"):
			if strings.HasSuffix(p, ".mjs") || strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".js") {
				hasClientTestChange = true
			}
		case strings.HasPrefix(p, "packages/client/src/") && strings.HasSuffix(p, ".ts"):
			if p != "packages/client/src/demo.ts" && p != "packages/client/src/index.ts" {
				clientProd = append(clientProd, p)
			}
		case strings.HasPrefix(p, "admin/src/") && strings.HasSuffix(p, ".test.ts"):
			adminTestFiles[p] = true
			adminTestDirs[filepath.ToSlash(filepath.Dir(p))] = true
		case isAdminProdFile(p):
			adminProd = append(adminProd, e)
		case strings.HasSuffix(p, "_test.go"):
			goTestPkgs[goPkgDir(p)] = true
		case isGoProdFile(p):
			pkg := goPkgDir(p)
			if !shouldExcludePackage(pkg) {
				goProdByPkg[pkg] = append(goProdByPkg[pkg], p)
			}
		}
	}

	// Enforce Go test-with-change + diff line coverage.
	addedLines, err := gitAddedLines(root, baseRef)
	if err != nil {
		return nil, err
	}
	goPkgs := make([]string, 0, len(goProdByPkg))
	for pkg := range goProdByPkg {
		goPkgs = append(goPkgs, pkg)
	}
	sort.Strings(goPkgs)

	for _, pkg := range goPkgs {
		if !goTestPkgs[pkg] && !(pkg == "cmd/hydro" && hasCrossCuttingGoTests) {
			problems = append(problems, fmt.Sprintf("Go package %s changed production code without adding/updating a *_test.go file", pkg))
		}
		files := goProdByPkg[pkg]
		pct, covered, total, err := measureDiffLineCoverage(root, pkg, files, addedLines)
		if err != nil {
			problems = append(problems, fmt.Sprintf("Go package %s diff coverage failed: %v", pkg, err))
			continue
		}
		if total > 0 && pct+1e-9 < minCover {
			problems = append(problems, fmt.Sprintf("Go package %s new/changed executable lines coverage %.1f%% (%d/%d) is below %.1f%%", pkg, pct, covered, total, minCover))
		}
	}

	// Enforce Admin SPA test-with-change.
	for _, e := range adminProd {
		dir := filepath.ToSlash(filepath.Dir(e.path))
		stem := strings.TrimSuffix(e.path, filepath.Ext(e.path))
		matchingTest := stem + ".test.ts"
		if e.status == "A" {
			if !adminTestFiles[matchingTest] && !adminTestDirs[dir] {
				problems = append(problems, fmt.Sprintf("Admin file %s added without a co-located .test.ts", e.path))
			}
			continue
		}
		if !adminTestFiles[matchingTest] && !adminTestDirs[dir] && !hasE2ETestChange {
			problems = append(problems, fmt.Sprintf("Admin file %s modified without updating a .test.ts in %s or an e2e spec", e.path, dir))
		}
	}

	// Enforce Client SDK test-with-change.
	if len(clientProd) > 0 && !hasClientTestChange {
		problems = append(problems, fmt.Sprintf("Client SDK changed (%s) without updating tests in packages/client/scripts/ or packages/client/test/", strings.Join(clientProd, ", ")))
	}

	sort.Strings(problems)
	return problems, nil
}

func isGoProdFile(p string) bool {
	if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || strings.HasSuffix(p, "_gen.go") || filepath.Base(p) == "doc.go" {
		return false
	}
	if !strings.Contains(p, "/") {
		return true
	}
	for _, prefix := range []string{"cmd/hydro/", "internal/", "modules/", "extension/", "tools/"} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func isAdminProdFile(p string) bool {
	if !strings.HasPrefix(p, "admin/src/") {
		return false
	}
	if strings.HasSuffix(p, ".test.ts") || strings.HasSuffix(p, ".d.ts") {
		return false
	}
	if !strings.HasSuffix(p, ".ts") && !strings.HasSuffix(p, ".svelte") {
		return false
	}
	switch p {
	case "admin/src/main.ts", "admin/src/lib/api/types.ts":
		return false
	}
	if strings.HasPrefix(p, "admin/src/lib/demo/") || strings.HasPrefix(p, "admin/src/lib/i18n/messages/") {
		return false
	}
	if strings.Contains(p, "LazyViewTest") {
		return false
	}
	return true
}

func goPkgDir(p string) string {
	dir := filepath.ToSlash(filepath.Dir(p))
	if dir == "." || dir == "" {
		return "."
	}
	return dir
}

func gitChangedEntries(root, baseRef string) ([]diffEntry, error) {
	rangeSpec := baseRef + "...HEAD"
	if baseRef == "HEAD" {
		rangeSpec = "HEAD"
	}
	cmd := exec.Command("git", "diff", "--name-status", "--diff-filter=AM", rangeSpec) // #nosec G204 -- git diff against caller ref
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git diff %s: %w", rangeSpec, err)
	}
	return parseNameStatus(string(out)), nil
}

func parseNameStatus(out string) []diffEntry {
	var entries []diffEntry
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		status := fields[0]
		if len(status) > 0 {
			status = status[:1]
		}
		entries = append(entries, diffEntry{status: status, path: filepath.ToSlash(fields[len(fields)-1])})
	}
	return entries
}

func gitAddedLines(root, baseRef string) (map[string]map[int]bool, error) {
	rangeSpec := baseRef + "...HEAD"
	if baseRef == "HEAD" {
		rangeSpec = "HEAD"
	}
	cmd := exec.Command("git", "diff", "-U0", "--diff-filter=AM", rangeSpec) // #nosec G204 -- git diff against caller ref
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git diff -U0 %s: %w", rangeSpec, err)
	}
	return parseUnifiedAddedLines(string(out)), nil
}

func parseUnifiedAddedLines(diffText string) map[string]map[int]bool {
	result := map[string]map[int]bool{}
	var curFile string
	var lineNum int
	for _, line := range strings.Split(diffText, "\n") {
		if strings.HasPrefix(line, "+++ b/") {
			curFile = filepath.ToSlash(strings.TrimPrefix(line, "+++ b/"))
			if result[curFile] == nil {
				result[curFile] = map[int]bool{}
			}
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			m := hunkHeaderRe.FindStringSubmatch(line)
			if len(m) >= 2 {
				lineNum, _ = strconv.Atoi(m[1])
			}
			continue
		}
		if curFile == "" {
			continue
		}
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			result[curFile][lineNum] = true
			lineNum++
		}
	}
	return result
}

func measureDiffLineCoverage(root, pkg string, files []string, addedLines map[string]map[int]bool) (float64, int, int, error) {
	tmpDir, err := os.MkdirTemp("", "hydrogo-diffcover-*")
	if err != nil {
		return 0, 0, 0, err
	}
	defer os.RemoveAll(tmpDir)

	profile := filepath.Join(tmpDir, "cover.out")
	target := "./" + pkg
	if pkg == "." {
		target = "."
	}
	cmd := exec.Command("go", "test", target, "-covermode=atomic", "-coverprofile="+profile, "-timeout=5m") // #nosec G204 -- testing changed package
	cmd.Dir = root
	cmd.Env = resolvedTempEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		return 0, 0, 0, fmt.Errorf("go test %s: %v\n%s", target, err, strings.TrimSpace(string(out)))
	}
	data, err := os.ReadFile(profile) // #nosec G304 -- temp coverprofile
	if err != nil {
		if os.IsNotExist(err) {
			return 100, 0, 0, nil
		}
		return 0, 0, 0, err
	}
	blocks := parseCoverBlocks(string(data))
	pct, covered, total := evalAddedLinesCoverage(blocks, files, addedLines)
	return pct, covered, total, nil
}

func parseCoverBlocks(profile string) []coverBlock {
	var blocks []coverBlock
	for _, line := range strings.Split(profile, "\n") {
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		m := coverLineRe.FindStringSubmatch(line)
		if len(m) != 5 {
			continue
		}
		file := strings.TrimPrefix(filepath.ToSlash(m[1]), modulePrefix+"/")
		start, _ := strconv.Atoi(m[2])
		end, _ := strconv.Atoi(m[3])
		count, _ := strconv.Atoi(m[4])
		blocks = append(blocks, coverBlock{file: file, startLine: start, endLine: end, count: count})
	}
	return blocks
}

func evalAddedLinesCoverage(blocks []coverBlock, files []string, addedLines map[string]map[int]bool) (float64, int, int) {
	fileSet := map[string]bool{}
	for _, f := range files {
		fileSet[filepath.ToSlash(f)] = true
	}
	total := 0
	covered := 0
	for _, b := range blocks {
		if !fileSet[b.file] {
			continue
		}
		lines := addedLines[b.file]
		if len(lines) == 0 {
			continue
		}
		touched := false
		for ln := b.startLine; ln <= b.endLine; ln++ {
			if lines[ln] {
				touched = true
				break
			}
		}
		if !touched {
			continue
		}
		total++
		if b.count > 0 {
			covered++
		}
	}
	if total == 0 {
		return 100, 0, 0
	}
	return float64(covered) * 100.0 / float64(total), covered, total
}
