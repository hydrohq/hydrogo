// Command confirmguard verifies that destructive or high-impact admin UI
// mutations under admin/src are guarded by confirmAction or ConfirmDialog.
//
// Checked patterns in *.svelte files (outside tests):
//   - api.delete(...)
//   - api.post/put/patch(...) targeting /api/v1/admin/... with /revoke,
//     /disable, /reset, /purge, /destroy, or /empty-trash
//
// A file satisfies the guard when it imports or calls confirmAction or
// ConfirmDialog. Individual lines with a deliberate reason may opt out using
// `// confirmguard:allow` or `<!-- confirmguard:allow -->`.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const allowMarker = "confirmguard:allow"

var (
	deleteCall       = regexp.MustCompile(`\bapi\.delete\s*\(`)
	destructiveWrite = regexp.MustCompile(`\bapi\.(?:post|put|patch)\s*\([^)]*['"` + "`" + `]/api/v1/admin/[^'"` + "`" + `]*(?:/revoke|/disable|/reset|/purge|/destroy|/empty-trash)`)
	confirmRef       = regexp.MustCompile(`\b(?:confirmAction|ConfirmDialog)\b`)
)

func main() {
	root := flag.String("root", "admin/src", "directory to scan")
	flag.Parse()

	problems, err := scan(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "confirmguard:", err)
		os.Exit(1)
	}
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, "confirmguard:", p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
	fmt.Printf("confirmguard: OK (all destructive admin mutations guarded in %s)\n", *root)
}

func scan(root string) ([]string, error) {
	var problems []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".svelte") || strings.Contains(path, ".test.") || strings.Contains(path, ".spec.") {
			return nil
		}
		fileProblems, err := scanFile(path)
		if err != nil {
			return err
		}
		problems = append(problems, fileProblems...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(problems)
	return problems, nil
}

func scanFile(path string) ([]string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- developer tool scanning the requested directory
	if err != nil {
		return nil, err
	}
	content := string(data)
	if confirmRef.MatchString(content) {
		return nil, nil
	}
	var problems []string
	scanner := bufio.NewScanner(strings.NewReader(content))
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		if strings.Contains(line, allowMarker) {
			continue
		}
		if deleteCall.MatchString(line) || destructiveWrite.MatchString(line) {
			problems = append(problems, fmt.Sprintf("%s:%d: unconfirmed destructive/mutating call (add confirmAction, ConfirmDialog, or // %s)", filepath.ToSlash(path), lineNo, allowMarker))
		}
	}
	return problems, scanner.Err()
}
