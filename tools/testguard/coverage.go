package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const modulePrefix = "github.com/hydrohq/hydrogo"

var excludedPackages = map[string]bool{
	"benchmarks":                        true,
	"content-types":                     true,
	"docs/api":                          true,
	"extension":                         true,
	"internal/contracts/customerorders": true,
	"internal/outbox":                   true,
	"internal/testdb":                   true,
	"internal/testhttp":                 true,
	"internal/testmysql":                true,
	"internal/testpostgres":             true,
	"migrations":                        true,
	"modules/commerce/providers":        true,
	"tests/contract":                    true,
	"tests/smoke":                       true,
	"tools/baselinegen":                 true,
	"tools/bench":                       true,
}

var coverPctPattern = regexp.MustCompile(`^total:\s+\(statements\)\s+(\d+(?:\.\d+)?)%`)

type pkgMeasure struct {
	pkg          string
	actual       float64
	noStatements bool
	err          error
}

func checkCoverage(root, baselinePath string, minNewPkg float64, update, allowDecrease bool) ([]string, error) {
	pkgs, err := discoverProductionPackages(root)
	if err != nil {
		return nil, err
	}
	results := measurePackages(root, pkgs)

	measured := map[string]float64{}
	var problems []string
	for _, r := range results {
		if r.err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", r.pkg, r.err))
			continue
		}
		if r.noStatements {
			continue
		}
		measured[r.pkg] = r.actual
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return problems, nil
	}

	fullBaseline := filepath.Join(root, filepath.FromSlash(baselinePath))
	known, baselineExists, err := readBaseline(fullBaseline)
	if err != nil {
		return nil, err
	}

	if update {
		next := map[string]float64{}
		for pkg, actual := range measured {
			floored := floorOneDecimal(actual)
			if old, ok := known[pkg]; ok && floored < old && !allowDecrease {
				problems = append(problems, fmt.Sprintf("%s: refusing to lower baseline from %.1f%% to %.1f%% (pass -allow-decrease if intentional)", pkg, old, floored))
				next[pkg] = old
				continue
			}
			next[pkg] = floored
		}
		if len(problems) > 0 {
			sort.Strings(problems)
			return problems, nil
		}
		if err := writeBaseline(fullBaseline, next); err != nil {
			return nil, err
		}
		fmt.Printf("testguard: updated %s (%d packages)\n", baselinePath, len(next))
		return nil, nil
	}

	if !baselineExists {
		return []string{fmt.Sprintf("coverage baseline %s does not exist; run go run ./tools/testguard -coverage -update", baselinePath)}, nil
	}

	problems = append(problems, compareCoverage(known, measured, minNewPkg)...)
	sort.Strings(problems)
	if len(problems) == 0 {
		fmt.Printf("testguard: %d production packages meet coverage baseline ratchet\n", len(measured))
	}
	return problems, nil
}

func compareCoverage(known, measured map[string]float64, minNewPkg float64) []string {
	var problems []string
	for pkg, actual := range measured {
		floor, ok := known[pkg]
		if !ok {
			if actual < minNewPkg {
				problems = append(problems, fmt.Sprintf("%s: NEW package coverage %.1f%% is below %.1f%% minimum (add tests and run go run ./tools/testguard -coverage -update)", pkg, actual, minNewPkg))
			}
			continue
		}
		if actual+1e-9 < floor {
			problems = append(problems, fmt.Sprintf("%s: coverage %.1f%% dropped below baseline floor %.1f%%", pkg, actual, floor))
		}
	}
	return problems
}

func discoverProductionPackages(root string) ([]string, error) {
	cmd := exec.Command("go", "list", "-f", "{{.ImportPath}} {{len .GoFiles}}", "./...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	var pkgs []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Fields(line)
		if len(parts) != 2 {
			continue
		}
		goFiles, err := strconv.Atoi(parts[1])
		if err != nil || goFiles == 0 {
			continue
		}
		rel := relPkgPath(parts[0])
		if shouldExcludePackage(rel) {
			continue
		}
		pkgs = append(pkgs, rel)
	}
	sort.Strings(pkgs)
	return pkgs, nil
}

func relPkgPath(importPath string) string {
	if importPath == modulePrefix {
		return "."
	}
	return strings.TrimPrefix(importPath, modulePrefix+"/")
}

func shouldExcludePackage(rel string) bool {
	if excludedPackages[rel] {
		return true
	}
	if strings.HasPrefix(rel, "tests/e2e/") || strings.HasPrefix(rel, "tests/fixtures/") {
		return true
	}
	return false
}

func measurePackages(root string, pkgs []string) []pkgMeasure {
	tmpDir, err := os.MkdirTemp("", "hydrogo-testguard-*")
	if err != nil {
		return []pkgMeasure{{pkg: ".", err: err}}
	}
	defer os.RemoveAll(tmpDir)

	if resolved, err := filepath.EvalSymlinks(tmpDir); err == nil {
		tmpDir = resolved
	}

	env := resolvedTempEnv()
	workers := runtime.GOMAXPROCS(0)
	if workers < 2 {
		workers = 2
	}
	if workers > 6 {
		workers = 6
	}

	jobs := make(chan string, len(pkgs))
	out := make([]pkgMeasure, len(pkgs))
	var wg sync.WaitGroup
	mu := sync.Mutex{}
	idx := 0

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pkg := range jobs {
				res := measureOnePackage(root, tmpDir, env, pkg)
				mu.Lock()
				out[idx] = res
				idx++
				mu.Unlock()
			}
		}()
	}

	for _, pkg := range pkgs {
		jobs <- pkg
	}
	close(jobs)
	wg.Wait()
	return out
}

func measureOnePackage(root, tmpDir string, env []string, pkg string) pkgMeasure {
	target := "./" + pkg
	if pkg == "." {
		target = "."
	}
	safeName := strings.ReplaceAll(pkg, "/", "_")
	if safeName == "." {
		safeName = "root"
	}
	profile := filepath.Join(tmpDir, safeName+".out")
	args := []string{"test", target, "-covermode=atomic", "-coverprofile=" + profile, "-timeout=5m"}
	if pkg == "cmd/hydro" || pkg == "internal/database" || pkg == "internal/database/baselinegen" {
		args = append(args, "-count=1")
	}
	cmd := exec.Command("go", args...) // #nosec G204 -- running go test on discovered repo packages
	cmd.Dir = root
	cmd.Env = env
	combined, err := cmd.CombinedOutput()
	if err != nil {
		return pkgMeasure{pkg: pkg, err: fmt.Errorf("go test failed: %v\n%s", err, strings.TrimSpace(string(combined)))}
	}
	if strings.Contains(string(combined), "[no statements]") {
		return pkgMeasure{pkg: pkg, noStatements: true}
	}
	if _, statErr := os.Stat(profile); statErr != nil {
		// Packages with no test files emit "? ... [no test files]" without a profile.
		if strings.Contains(string(combined), "[no test files]") {
			return pkgMeasure{pkg: pkg, actual: 0.0}
		}
		return pkgMeasure{pkg: pkg, noStatements: true}
	}
	pct, noStmt, err := parseCoverTotal(root, profile)
	if err != nil {
		return pkgMeasure{pkg: pkg, err: err}
	}
	return pkgMeasure{pkg: pkg, actual: pct, noStatements: noStmt}
}

func parseCoverTotal(root, profile string) (float64, bool, error) {
	cmd := exec.Command("go", "tool", "cover", "-func="+profile) // #nosec G204 -- reading generated coverprofile
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return 0, false, fmt.Errorf("go tool cover: %v (%s)", err, strings.TrimSpace(stderr.String()))
	}
	for _, line := range strings.Split(string(out), "\n") {
		m := coverPctPattern.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) == 2 {
			val, err := strconv.ParseFloat(m[1], 64)
			if err != nil {
				return 0, false, err
			}
			return val, false, nil
		}
	}
	return 0, true, nil
}

func floorOneDecimal(v float64) float64 {
	return math.Floor(v*10+1e-9) / 10
}

func readBaseline(path string) (map[string]float64, bool, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- configured baseline path
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]float64{}, false, nil
		}
		return nil, false, err
	}
	result := map[string]float64{}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, false, fmt.Errorf("parse baseline %s: %w", path, err)
	}
	return result, true, nil
}

func writeBaseline(path string, value map[string]float64) error {
	keys := make([]string, 0, len(value))
	for k := range value {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("{\n")
	for i, k := range keys {
		fmt.Fprintf(&b, "  %q: %.1f", k, value[k])
		if i < len(keys)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}
