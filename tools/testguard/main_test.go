package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanGoSkipsAcceptsGuardedAndRejectsUnguarded(t *testing.T) {
	skipCall := "t." + "Skip"
	code := "package demo\n" +
		"func TestGuarded(t *testing.T) {\n" +
		"\tif os.Getenv(\"HYDRO_TEST_POSTGRES_URL\") == \"\" {\n" +
		"\t\t" + skipCall + "(\"not set\")\n" +
		"\t}\n" +
		"}\n" +
		"func TestAllowed(t *testing.T) {\n" +
		"\t// testguard:" + "allow-skip environment specific\n" +
		"\t" + skipCall + "(\"skip\")\n" +
		"}\n" +
		"func TestCommented(t *testing.T) {\n" +
		"\t// " + skipCall + "(\"ignored comment\")\n" +
		"}\n" +
		"func TestBad(t *testing.T) {\n" +
		"\t" + skipCall + "(\"lazy\")\n" +
		"}\n"
	problems := scanGoSkips("demo/a_test.go", code)
	if len(problems) != 1 || !strings.Contains(problems[0], ":15:") {
		t.Fatalf("expected exactly 1 unguarded skip at line 15, got %v", problems)
	}
}

func TestScanJSSkipsRejectsSkipAndOnly(t *testing.T) {
	code := `
test("ok", () => {});
test.skip("no", () => {});
describe.only("focused", () => {});
test.skip(cond, "allowed"); // testguard:allow-skip credentials
fit("nope", () => {});
`
	problems := scanJSSkips("admin/src/a.test.ts", code)
	if len(problems) != 3 {
		t.Fatalf("expected 3 JS problems, got %d: %v", len(problems), problems)
	}
}

func TestCompareCoverageRatchetAndNewPackages(t *testing.T) {
	known := map[string]float64{
		"internal/a": 70.0,
		"internal/b": 80.0,
	}
	measured := map[string]float64{
		"internal/a": 72.3,
		"internal/b": 79.4,
		"internal/c": 60.0,
		"internal/d": 80.0,
	}
	problems := compareCoverage(known, measured, 75.0)
	if len(problems) != 2 {
		t.Fatalf("expected 2 problems, got %v", problems)
	}
	joined := strings.Join(problems, "\n")
	if !strings.Contains(joined, "internal/b") || !strings.Contains(joined, "internal/c") {
		t.Fatalf("unexpected problems: %s", joined)
	}
}

func TestBaselineRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "baseline.json")
	in := map[string]float64{
		"modules/b":  81.2,
		"internal/a": 75.0,
	}
	if err := writeBaseline(path, in); err != nil {
		t.Fatalf("writeBaseline: %v", err)
	}
	out, exists, err := readBaseline(path)
	if err != nil || !exists {
		t.Fatalf("readBaseline: exists=%v err=%v", exists, err)
	}
	if out["internal/a"] != 75.0 || out["modules/b"] != 81.2 {
		t.Fatalf("unexpected round-trip baseline: %v", out)
	}
	if got := floorOneDecimal(79.99); got != 79.9 {
		t.Fatalf("floorOneDecimal(79.99) = %v, want 79.9", got)
	}
}

func TestStrictDefaultThresholds(t *testing.T) {
	if defaultDiffMinCover != 90.0 {
		t.Fatalf("defaultDiffMinCover = %v, want 90.0", defaultDiffMinCover)
	}
	if defaultMinNewPkg != 85.0 {
		t.Fatalf("defaultMinNewPkg = %v, want 85.0", defaultMinNewPkg)
	}
}

func TestDiffParsingAndLineCoverage(t *testing.T) {
	ns := parseNameStatus("M\tinternal/a/foo.go\nA\tadmin/src/lib/New.svelte\n")
	if len(ns) != 2 || ns[0].status != "M" || ns[1].status != "A" {
		t.Fatalf("unexpected parseNameStatus: %+v", ns)
	}

	diffText := `diff --git a/internal/a/foo.go b/internal/a/foo.go
--- a/internal/a/foo.go
+++ b/internal/a/foo.go
@@ -10,0 +11,2 @@ func Foo() {
+	x := 1
+	y := 2
`
	added := parseUnifiedAddedLines(diffText)
	if !added["internal/a/foo.go"][11] || !added["internal/a/foo.go"][12] {
		t.Fatalf("unexpected added lines: %+v", added)
	}

	profile := `mode: atomic
github.com/hydrohq/hydrogo/internal/a/foo.go:11.2,11.8 1 1
github.com/hydrohq/hydrogo/internal/a/foo.go:12.2,12.8 1 0
github.com/hydrohq/hydrogo/internal/a/foo.go:20.2,20.8 1 0
`
	blocks := parseCoverBlocks(profile)
	pct, covered, total := evalAddedLinesCoverage(blocks, []string{"internal/a/foo.go"}, added)
	if covered != 1 || total != 2 || pct != 50.0 {
		t.Fatalf("evalAddedLinesCoverage = (%.1f, %d, %d), want (50.0, 1, 2)", pct, covered, total)
	}
}

func TestFileClassifiers(t *testing.T) {
	if !isGoProdFile("internal/foo/bar.go") || isGoProdFile("internal/foo/bar_test.go") || isGoProdFile("internal/foo/doc.go") {
		t.Fatal("unexpected isGoProdFile classification")
	}
	if !isAdminProdFile("admin/src/lib/Foo.svelte") || isAdminProdFile("admin/src/lib/Foo.test.ts") || isAdminProdFile("admin/src/lib/i18n/messages/en.ts") {
		t.Fatal("unexpected isAdminProdFile classification")
	}
	if relPkgPath("github.com/hydrohq/hydrogo") != "." {
		t.Fatal("root package path mismatch")
	}
	if !shouldExcludePackage("internal/testdb") || shouldExcludePackage("internal/auth") {
		t.Fatal("unexpected shouldExcludePackage classification")
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestCheckAntiSkipAndDiffInTempRepo(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.email", "test@example.test")
	runGit(t, dir, "config", "user.name", "Test User")

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/demo\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "internal", "calc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "admin", "src", "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "packages", "client", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "calc", "calc.go"), []byte("package calc\n\nfunc Add(a, b int) int { return a + b }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "initial")

	// Add untested production changes across Go, Admin, and Client SDK.
	if err := os.WriteFile(filepath.Join(dir, "internal", "calc", "calc.go"), []byte("package calc\n\nfunc Add(a, b int) int { return a + b }\nfunc Sub(a, b int) int { return a - b }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "admin", "src", "lib", "Widget.svelte"), []byte("<p>hi</p>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "packages", "client", "src", "sdk.ts"), []byte("export const v = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "checkout", "-b", "feat/untested")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "untested changes")

	problems, err := checkDiff(dir, "main", 80.0)
	if err != nil {
		t.Fatalf("checkDiff: %v", err)
	}
	joined := strings.Join(problems, "\n")
	for _, want := range []string{
		"Go package internal/calc changed production code without adding/updating a *_test.go file",
		"Admin file admin/src/lib/Widget.svelte added without a co-located .test.ts",
		"Client SDK changed (packages/client/src/sdk.ts)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected problem %q in:\n%s", want, joined)
		}
	}

	// Add tests covering the new Go function plus Admin and Client test files.
	if err := os.WriteFile(filepath.Join(dir, "internal", "calc", "calc_test.go"), []byte("package calc\n\nimport \"testing\"\n\nfunc TestSub(t *testing.T) {\n\tif Sub(5, 2) != 3 { t.Fatal(\"bad\") }\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "admin", "src", "lib", "Widget.test.ts"), []byte("export {};\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "packages", "client", "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "packages", "client", "scripts", "sdk.mjs"), []byte("console.log('ok');\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "add tests")

	problems, err = checkDiff(dir, "main", 80.0)
	if err != nil {
		t.Fatalf("checkDiff after tests: %v", err)
	}
	if len(problems) != 0 {
		t.Fatalf("expected 0 problems after adding tests, got %v", problems)
	}

	// Verify checkAntiSkip finds nothing clean and flags unguarded skip.
	if skipProblems, err := checkAntiSkip(dir); err != nil || len(skipProblems) != 0 {
		t.Fatalf("expected clean antiskip, got problems=%v err=%v", skipProblems, err)
	}
	skipCall := "t." + "Skip"
	badTest := "package calc\nimport \"testing\"\nfunc TestX(t *testing.T) { " + skipCall + "(\"bad\") }\n"
	if err := os.WriteFile(filepath.Join(dir, "internal", "calc", "bad_test.go"), []byte(badTest), 0o600); err != nil {
		t.Fatal(err)
	}
	skipProblems, err := checkAntiSkip(dir)
	if err != nil || len(skipProblems) != 1 {
		t.Fatalf("expected 1 antiskip problem, got problems=%v err=%v", skipProblems, err)
	}
}

func TestCheckCoverageUpdateAndRatchetInTempModule(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+modulePrefix+"\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "internal", "mathx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "mathx", "math.go"), []byte("package mathx\n\nfunc Double(n int) int { return n * 2 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "mathx", "math_test.go"), []byte("package mathx\n\nimport \"testing\"\n\nfunc TestDouble(t *testing.T) {\n\tif Double(2) != 4 { t.Fatal(\"bad\") }\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	baseline := "tools/testguard/coverage-baseline.json"
	// Missing baseline reports error.
	if problems, err := checkCoverage(dir, baseline, 75.0, false, false); err != nil || len(problems) != 1 {
		t.Fatalf("expected missing baseline problem, got %v err=%v", problems, err)
	}
	// Update writes baseline cleanly.
	if problems, err := checkCoverage(dir, baseline, 75.0, true, false); err != nil || len(problems) != 0 {
		t.Fatalf("update failed: problems=%v err=%v", problems, err)
	}
	// Ratchet passes.
	if problems, err := checkCoverage(dir, baseline, 75.0, false, false); err != nil || len(problems) != 0 {
		t.Fatalf("ratchet check failed: problems=%v err=%v", problems, err)
	}
	// Adding untested function drops coverage and refuses update without -allow-decrease.
	if err := os.WriteFile(filepath.Join(dir, "internal", "mathx", "math.go"), []byte("package mathx\n\nfunc Double(n int) int { return n * 2 }\nfunc Triple(n int) int { return n * 3 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if problems, err := checkCoverage(dir, baseline, 75.0, false, false); err != nil || len(problems) != 1 {
		t.Fatalf("expected regression failure, got %v err=%v", problems, err)
	}
	if problems, err := checkCoverage(dir, baseline, 75.0, true, false); err != nil || len(problems) != 1 {
		t.Fatalf("expected decrease refusal, got %v err=%v", problems, err)
	}
	// Explicit allowDecrease updates baseline cleanly.
	if problems, err := checkCoverage(dir, baseline, 75.0, true, true); err != nil || len(problems) != 0 {
		t.Fatalf("allowDecrease update failed: problems=%v err=%v", problems, err)
	}
	// Package without test files reports 0% cleanly instead of crashing.
	if err := os.MkdirAll(filepath.Join(dir, "internal", "notest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "notest", "a.go"), []byte("package notest\n\nfunc F() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if problems, err := checkCoverage(dir, baseline, 75.0, false, false); err != nil || len(problems) != 1 || !strings.Contains(problems[0], "internal/notest") {
		t.Fatalf("expected new 0%% package failure, got problems=%v err=%v", problems, err)
	}
}

func TestResolvedTempEnvStripsExternalDBVars(t *testing.T) {
	t.Setenv("HYDRO_TEST_POSTGRES_URL", "postgres://ignored")
	t.Setenv("HYDRO_TEST_REDIS_URL", "redis://ignored")
	t.Setenv("HYDRO_TEST_MYSQL_URL", "mysql://ignored")
	for _, entry := range resolvedTempEnv() {
		if strings.HasPrefix(entry, "HYDRO_TEST_POSTGRES_URL=") ||
			strings.HasPrefix(entry, "HYDRO_TEST_REDIS_URL=") ||
			strings.HasPrefix(entry, "HYDRO_TEST_MYSQL_URL=") {
			t.Fatalf("expected external DB env stripped, found %s", entry)
		}
	}
}

func TestGuardWindowsAndAllowSkipEdgeCases(t *testing.T) {
	lines := []string{
		"package p",
		"func TestPrev(t *testing.T) {",
		"	// testguard:" + "allow-skip prev only",
		"}",
		"func TestPingFail(t *testing.T) {",
		"	err := ping()",
		"	if err != nil {",
		"		t." + "Skip(\"Ping unavailable\")",
		"	}",
		"}",
	}
	if !hasGoGuard(lines, 7) {
		t.Fatal("expected ping/unavailable err guard to pass")
	}
	js := "// testguard:" + "allow-skip needs live env\ntest.skip('x', () => {});\n"
	if got := scanJSSkips("e2e/a.spec.ts", js); len(got) != 0 {
		t.Fatalf("expected allow-skip comment on previous line to pass, got %v", got)
	}
	jsBad := "const note = 'ok'; // testguard:" + "allow-skip\ntest.skip('x', () => {});\n"
	if got := scanJSSkips("e2e/a.spec.ts", jsBad); len(got) != 1 {
		t.Fatalf("expected non-comment previous line NOT to exempt skip, got %v", got)
	}
	if problems, _, err := readBaseline(filepath.Join(t.TempDir(), "missing.json")); err != nil || len(problems) != 0 {
		t.Fatalf("expected empty missing baseline, got %v err=%v", problems, err)
	}
	badPath := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badPath, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readBaseline(badPath); err == nil {
		t.Fatal("expected malformed baseline error")
	}
	if _, exists, err := readBaseline(filepath.Join(t.TempDir(), "nope.json")); err != nil || exists {
		t.Fatalf("expected exists=false err=nil, got %v %v", exists, err)
	}
	if !isGoProdFile("hydrogo.go") || isGoProdFile("docs/foo.go") || !isAdminProdFile("admin/src/App.svelte") || isAdminProdFile("admin/src/lib/api/types.ts") || isAdminProdFile("admin/src/lib/demo/seed.ts") || isAdminProdFile("admin/src/lib/components/shell/LazyViewTestHost.svelte") {
		t.Fatal("classifier edge case mismatch")
	}
	if goPkgDir("hydrogo.go") != "." || !shouldExcludePackage("tests/e2e/support/seedroles") {
		t.Fatal("package path edge case mismatch")
	}
}

func TestRunCLIFlagsInTempRepo(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.email", "test@example.test")
	runGit(t, dir, "config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+modulePrefix+"\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "internal", "ok"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "ok", "ok.go"), []byte("package ok\n\nfunc V() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "ok", "ok_test.go"), []byte("package ok\n\nimport \"testing\"\n\nfunc TestV(t *testing.T) { if V() != 1 { t.Fatal() } }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "init")

	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })

	if code := run([]string{"-antiskip"}); code != 0 {
		t.Fatalf("run -antiskip = %d, want 0", code)
	}
	if code := run([]string{"-coverage", "-update"}); code != 0 {
		t.Fatalf("run -coverage -update = %d, want 0", code)
	}
	if code := run([]string{"-coverage", "-diff-base", "main"}); code != 0 {
		t.Fatalf("run -coverage -diff-base = %d, want 0", code)
	}
	if code := run([]string{"-unknown-flag"}); code != 2 {
		t.Fatalf("run -unknown-flag = %d, want 2", code)
	}
}
