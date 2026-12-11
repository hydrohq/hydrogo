package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

type buildPluginSpec struct {
	ImportPath string
	Version    string
	LocalDir   string
}

var validImportPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
var validModuleVer = regexp.MustCompile(`^[A-Za-z0-9.+_-]+$`)

func buildCommand(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var withSpecs repeatedFlag
	defaultOut := "hydro"
	if runtime.GOOS == "windows" {
		defaultOut = "hydro.exe"
	}
	outputPath := fs.String("output", defaultOut, "output binary path")
	coreDirFlag := fs.String("core-dir", "", "path to a HydroGo core checkout (defaults to current directory)")
	goBinFlag := fs.String("go-bin", "", "path to go binary or bin directory (defaults to HYDRO_GO_BIN or PATH)")
	fs.Var(&withSpecs, "with", "Go plugin module import path (with optional @version) or local module directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	coreDir, err := resolveBuildCoreDir(*coreDirFlag, cwd)
	if err != nil {
		return err
	}
	goBin, err := resolveGoBinary(*goBinFlag)
	if err != nil {
		return err
	}
	absOut := *outputPath
	if strings.TrimSpace(absOut) == "" {
		return errors.New("--output path cannot be empty")
	}
	if !filepath.IsAbs(absOut) {
		absOut = filepath.Join(cwd, absOut)
	}

	specs := make([]buildPluginSpec, 0, len(withSpecs))
	seen := make(map[string]struct{}, len(withSpecs))
	for _, raw := range withSpecs {
		spec, err := parseBuildPluginSpec(raw, cwd)
		if err != nil {
			return err
		}
		if _, dup := seen[spec.ImportPath]; dup {
			continue
		}
		seen[spec.ImportPath] = struct{}{}
		specs = append(specs, spec)
	}

	if err := runCustomBinaryBuild(goBin, coreDir, absOut, specs, stderr); err != nil {
		return err
	}
	if stdout != nil {
		_, _ = fmt.Fprintf(stdout, "built %s\n", absOut)
	}
	return nil
}

func resolveBuildCoreDir(flagVal, cwd string) (string, error) {
	candidate := strings.TrimSpace(flagVal)
	if candidate == "" {
		candidate = cwd
	} else if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(cwd, candidate)
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	modBytes, err := os.ReadFile(filepath.Join(abs, "go.mod")) // #nosec G304 -- user-selected core checkout directory
	if err != nil {
		if flagVal == "" {
			return "", errors.New("--core-dir PATH is required when not running inside a HydroGo checkout")
		}
		return "", fmt.Errorf("read core go.mod: %w", err)
	}
	modPath := parseGoModModulePath(string(modBytes))
	if modPath != "github.com/hydrohq/hydrogo" {
		return "", fmt.Errorf("%s is not a HydroGo checkout (found module %q)", abs, modPath)
	}
	return abs, nil
}

func parseBuildPluginSpec(raw, cwd string) (buildPluginSpec, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n\"'`;") {
		return buildPluginSpec{}, fmt.Errorf("invalid --with plugin specification %q", raw)
	}
	localCandidate := trimmed
	if !filepath.IsAbs(localCandidate) {
		localCandidate = filepath.Join(cwd, localCandidate)
	}
	if info, err := os.Stat(localCandidate); err == nil && info.IsDir() {
		absDir, err := filepath.Abs(localCandidate)
		if err != nil {
			return buildPluginSpec{}, err
		}
		modBytes, err := os.ReadFile(filepath.Join(absDir, "go.mod")) // #nosec G304 -- user-selected plugin module directory
		if err != nil {
			return buildPluginSpec{}, fmt.Errorf("plugin directory %q must contain go.mod: %w", trimmed, err)
		}
		modPath := parseGoModModulePath(string(modBytes))
		if modPath == "" || !validImportPath.MatchString(modPath) {
			return buildPluginSpec{}, fmt.Errorf("invalid module path %q in %s", modPath, filepath.Join(absDir, "go.mod"))
		}
		return buildPluginSpec{
			ImportPath: modPath,
			Version:    "v0.0.0",
			LocalDir:   absDir,
		}, nil
	}

	importPath, version, hasAt := strings.Cut(trimmed, "@")
	if !strings.Contains(importPath, "/") || strings.Contains(importPath, "..") || !validImportPath.MatchString(importPath) {
		return buildPluginSpec{}, fmt.Errorf("invalid Go module import path %q", importPath)
	}
	if hasAt {
		if version == "" || !validModuleVer.MatchString(version) {
			return buildPluginSpec{}, fmt.Errorf("invalid module version %q in %q", version, raw)
		}
	}
	return buildPluginSpec{
		ImportPath: importPath,
		Version:    version,
	}, nil
}

func parseGoModModulePath(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "module ") {
			mod := strings.TrimSpace(strings.TrimPrefix(trimmed, "module "))
			if idx := strings.Index(mod, "//"); idx >= 0 {
				mod = strings.TrimSpace(mod[:idx])
			}
			return strings.Trim(mod, `"`)
		}
	}
	return ""
}

func renderPluginImportsGo(importPaths []string) string {
	sorted := append([]string(nil), importPaths...)
	sort.Strings(sorted)
	var b strings.Builder
	b.WriteString("// Code generated by hydro build. DO NOT EDIT.\n")
	b.WriteString("package main\n\n")
	if len(sorted) > 0 {
		b.WriteString("import (\n")
		for _, imp := range sorted {
			b.WriteString("\t_ ")
			b.WriteString(fmt.Sprintf("%q", imp))
			b.WriteString("\n")
		}
		b.WriteString(")\n")
	}
	return b.String()
}

func resolveGoBinary(flagVal string) (string, error) {
	return resolveGoBinaryWith(flagVal, os.Getenv("HYDRO_GO_BIN"), exec.LookPath, os.Stat, runtime.GOOS, os.UserHomeDir)
}

func resolveGoBinaryWith(flagVal, envVal string, lookPath func(string) (string, error), stat func(string) (os.FileInfo, error), goos string, homeDir func() (string, error)) (string, error) {
	exeName := "go"
	if goos == "windows" {
		exeName = "go.exe"
	}

	explicit := strings.TrimSpace(flagVal)
	if explicit == "" {
		explicit = strings.TrimSpace(envVal)
	}
	if explicit != "" {
		resolved, err := validateGoCandidate(explicit, exeName, stat, goos)
		if err != nil {
			return "", fmt.Errorf("invalid go toolchain path %q: %w", explicit, err)
		}
		return resolved, nil
	}

	if lookPath != nil {
		if found, err := lookPath(exeName); err == nil && found != "" {
			return found, nil
		}
	}

	var candidates []string
	if homeDir != nil {
		if home, err := homeDir(); err == nil && home != "" {
			if goos == "windows" {
				if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
					candidates = append(candidates, filepath.Join(localApp, "HydroGo", "go", "bin", exeName))
				}
			} else {
				candidates = append(candidates, filepath.Join(home, ".local", "go", "bin", exeName))
			}
		}
	}
	if goos == "windows" {
		candidates = append(candidates, filepath.Join(`C:\Program Files\Go\bin`, exeName))
	} else {
		candidates = append(candidates, "/usr/local/go/bin/"+exeName, "/opt/homebrew/bin/"+exeName)
	}

	for _, cand := range candidates {
		if resolved, err := validateGoCandidate(cand, exeName, stat, goos); err == nil {
			return resolved, nil
		}
	}

	return "", errors.New("go toolchain not found in PATH — install Go automatically with 'HYDRO_INSTALL_GO=1 sh install.sh' (or visit https://go.dev/dl/), or pass --go-bin /path/to/go (or set HYDRO_GO_BIN)")
}

func validateGoCandidate(candidate, exeName string, stat func(string) (os.FileInfo, error), goos string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(candidate))
	info, err := stat(cleaned)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		for _, sub := range []string{filepath.Join(cleaned, exeName), filepath.Join(cleaned, "bin", exeName)} {
			if subInfo, subErr := stat(sub); subErr == nil && !subInfo.IsDir() && (goos == "windows" || subInfo.Mode()&0o111 != 0) {
				return sub, nil
			}
		}
		return "", errors.New("directory does not contain executable go binary")
	}
	if goos != "windows" && info.Mode()&0o111 == 0 {
		return "", errors.New("file is not executable")
	}
	return cleaned, nil
}

func runCustomBinaryBuild(goBin, coreDir, outputPath string, specs []buildPluginSpec, stderr io.Writer) error {
	if len(specs) == 0 {
		return runGoTool(goBin, coreDir, stderr, "build", "-o", outputPath, "./cmd/hydro")
	}

	tmpDir, err := os.MkdirTemp("", "hydro-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	tmpMod := filepath.Join(tmpDir, "go.mod")
	tmpSum := filepath.Join(tmpDir, "go.sum")
	modBytes, err := os.ReadFile(filepath.Join(coreDir, "go.mod")) // #nosec G304 -- verified core go.mod
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmpMod, modBytes, 0o600); err != nil { // #nosec G703 -- private temp build directory created by os.MkdirTemp
		return err
	}
	if sumBytes, err := os.ReadFile(filepath.Join(coreDir, "go.sum")); err == nil { // #nosec G304 -- verified core go.sum
		if err := os.WriteFile(tmpSum, sumBytes, 0o600); err != nil { // #nosec G703 -- private temp build directory created by os.MkdirTemp
			return err
		}
	}

	imports := make([]string, 0, len(specs))
	for _, spec := range specs {
		imports = append(imports, spec.ImportPath)
		if spec.LocalDir != "" {
			if err := runGoTool(goBin, coreDir, stderr, "mod", "edit", "-modfile="+tmpMod,
				"-require="+spec.ImportPath+"@"+spec.Version,
				"-replace="+spec.ImportPath+"="+spec.LocalDir); err != nil {
				return err
			}
		} else {
			target := spec.ImportPath
			if spec.Version != "" {
				target += "@" + spec.Version
			}
			if err := runGoTool(goBin, coreDir, stderr, "get", "-modfile="+tmpMod, target); err != nil {
				return err
			}
		}
	}

	genPath := filepath.Join(tmpDir, "zz_hydro_plugins_gen.go")
	if err := os.WriteFile(genPath, []byte(renderPluginImportsGo(imports)), 0o600); err != nil {
		return err
	}
	overlay := struct {
		Replace map[string]string `json:"Replace"`
	}{
		Replace: map[string]string{
			filepath.Join(coreDir, "cmd", "hydro", "zz_hydro_plugins_gen.go"): genPath,
		},
	}
	overlayBytes, err := json.Marshal(overlay)
	if err != nil {
		return err
	}
	overlayPath := filepath.Join(tmpDir, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayBytes, 0o600); err != nil {
		return err
	}

	return runGoTool(goBin, coreDir, stderr, "build", "-mod=mod", "-modfile="+tmpMod, "-overlay="+overlayPath, "-o", outputPath, "./cmd/hydro")
}

func runGoTool(goBin, dir string, stderr io.Writer, args ...string) error {
	cmd := exec.Command(goBin, args...) // #nosec G204 G702 -- invokes validated go toolchain executable with structured args, no shell
	cmd.Dir = dir
	var combined bytes.Buffer
	cmd.Stdout = &combined
	cmd.Stderr = &combined
	if err := cmd.Run(); err != nil {
		if stderr != nil && combined.Len() > 0 {
			_, _ = stderr.Write(combined.Bytes())
		}
		return fmt.Errorf("go %s: %w", args[0], err)
	}
	return nil
}
