// Command htmlguard keeps raw HTML injection points out of the admin app.
//
// The admin renders everything through Svelte interpolation, which escapes on
// its own. A hand-written sink is the way an XSS gets back in, so this guard
// fails on any of them under admin/src:
//
//   - {@html ...}                       (raw markup in a Svelte template)
//   - element.innerHTML = <not empty>   (parsed markup assignment)
//   - element.outerHTML = <not empty>
//   - element.insertAdjacentHTML(...)
//   - document.write(...)               (parsed markup, blocks the parser)
//
// Clearing a container with `el.innerHTML = ”` is allowed: no markup goes in.
// A single line can opt out with a `// htmlguard:allow` marker, so the rare
// fixed document skeleton states its reason next to the line instead of
// exempting a whole file.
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

const allowMarker = "htmlguard:allow"

var (
	rawMarkup          = regexp.MustCompile(`(?i)\{@html\b`)
	markupAssign       = regexp.MustCompile(`(?i)\.(?:inner|outer)HTML\s*=\s*(.*)$`)
	adjacentHTML       = regexp.MustCompile(`(?i)\.insertAdjacentHTML\s*\(`)
	documentWrite      = regexp.MustCompile(`(?i)\b(?:document|doc)\.write(?:ln)?\s*\(`)
	setHTMLUnsafe      = regexp.MustCompile(`(?i)\.setHTMLUnsafe\s*\(`)
	setHTML            = regexp.MustCompile(`(?i)\.setHTML\s*\(`)
	contextualFragment = regexp.MustCompile(`(?i)\.createContextualFragment\s*\(`)
	srcdoc             = regexp.MustCompile(`(?i)(?:\.srcdoc\s*=|setAttribute\s*\(\s*['\"]srcdoc['\"])`)
	// A clear must name a literal. A bare trailing '=' (value on the next line)
	// is an assignment, not a clear.
	emptyAssignment = regexp.MustCompile("^(?:''|\"\"|``|null|undefined)\\s*;?\\s*$")
)

func main() {
	root := flag.String("root", "admin/src", "directory to scan")
	flag.Parse()

	problems, err := scan(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "htmlguard:", err)
		os.Exit(1)
	}
	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, "htmlguard:", problem)
	}
	if len(problems) != 0 {
		os.Exit(1)
	}
	fmt.Println("htmlguard: OK (no raw HTML sinks in admin/src)")
}

// scan reports every raw markup sink found under root.
func scan(root string) ([]string, error) {
	files, err := sourceFiles(root)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, name := range files {
		data, err := os.ReadFile(name) // #nosec G304 -- developer tool reading the repository paths it listed
		if err != nil {
			return nil, err
		}
		problems = append(problems, inspect(name, string(data))...)
	}
	return problems, nil
}

// sourceFiles lists the scripts and templates that make up the admin app. It
// walks the tree rather than asking git, so a file is checked the moment it is
// written, and no subprocess is spawned with a caller-supplied path.
func sourceFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(name) {
		case ".svelte", ".ts", ".js", ".mjs":
			files = append(files, filepath.ToSlash(name))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	sort.Strings(files)
	return files, nil
}

// inspect returns the violations in one file's source.
func inspect(name string, source string) []string {
	var problems []string
	scanner := bufio.NewScanner(strings.NewReader(source))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		text := scanner.Text()
		trimmed := strings.TrimSpace(text)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "<!--") {
			continue
		}
		if strings.Contains(text, allowMarker) {
			continue
		}
		switch {
		case rawMarkup.MatchString(text):
			problems = append(problems, fmt.Sprintf("%s:%d: {@html} renders raw markup; build nodes in $lib/security/html instead", name, line))
		case adjacentHTML.MatchString(text):
			problems = append(problems, fmt.Sprintf("%s:%d: insertAdjacentHTML parses markup; build nodes in $lib/security/html instead", name, line))
		case documentWrite.MatchString(text):
			problems = append(problems, fmt.Sprintf("%s:%d: document.write parses markup; use openPrintDocument from $lib/security/html", name, line))
		case setHTMLUnsafe.MatchString(text):
			problems = append(problems, fmt.Sprintf("%s:%d: setHTMLUnsafe parses markup; build nodes in $lib/security/html instead", name, line))
		case setHTML.MatchString(text):
			problems = append(problems, fmt.Sprintf("%s:%d: setHTML parses markup; build nodes in $lib/security/html instead", name, line))
		case contextualFragment.MatchString(text):
			problems = append(problems, fmt.Sprintf("%s:%d: createContextualFragment parses markup; build nodes in $lib/security/html instead", name, line))
		case srcdoc.MatchString(text):
			problems = append(problems, fmt.Sprintf("%s:%d: srcdoc renders raw markup; build nodes in $lib/security/html instead", name, line))
		case markupAssign.MatchString(text):
			if rest := markupAssign.FindStringSubmatch(text); len(rest) == 2 && emptyAssignment.MatchString(rest[1]) {
				continue // clearing a container is not injection
			}
			problems = append(problems, fmt.Sprintf("%s:%d: innerHTML/outerHTML assignment parses markup; build nodes in $lib/security/html instead", name, line))
		}
	}
	if err := scanner.Err(); err != nil {
		problems = append(problems, fmt.Sprintf("%s: %v", name, err))
	}
	return problems
}
