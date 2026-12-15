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

type buildCoreSource struct {
	Dir     string
	Version string // resolved semver like "v0.16.0" when fetched from module cache; empty for local checkout
}

type customBuildOptions struct {
	GoBin    string
	Core     buildCoreSource
	Output   string
	Specs    []buildPluginSpec
	TargetOS string
	Arch     string
}

var validImportPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
var validModuleVer = regexp.MustCompile(`^[A-Za-z0-9.+_-]+$`)
var validTargetIdent = regexp.MustCompile(`^[a-z0-9]+$`)

func buildCommand(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var withSpecs repeatedFlag
	outputFlag := fs.String("output", "", "output binary path (defaults to hydro.build.yaml output or hydro)")
	manifestFlag := fs.String("manifest", "", "path to hydro.build.yaml (auto-detected in current directory if present)")
	coreVerFlag := fs.String("core", "", "HydroGo module version (e.g. v0.16.0 or latest) when building outside a core checkout")
	coreDirFlag := fs.String("core-dir", "", "path to a local HydroGo core checkout")
	goBinFlag := fs.String("go-bin", "", "path to go binary or bin directory (defaults to HYDRO_GO_BIN or PATH)")
	goosFlag := fs.String("goos", "", "optional target GOOS for cross-compilation (e.g. linux)")
	goarchFlag := fs.String("goarch", "", "optional target GOARCH for cross-compilation (e.g. amd64)")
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
	manifestPath, manifest, hasManifest, err := resolveBuildManifest(*manifestFlag, cwd)
	if err != nil {
		return err
	}
	manifestDir := cwd
	if hasManifest {
		manifestDir = filepath.Dir(manifestPath)
	}

	goBin, err := resolveGoBinary(*goBinFlag)
	if err != nil {
		return err
	}

	coreVer := strings.TrimSpace(*coreVerFlag)
	if coreVer == "" && hasManifest {
		coreVer = strings.TrimSpace(manifest.Core)
	}
	coreSrc, err := resolveBuildCoreSource(goBin, *coreDirFlag, coreVer, cwd, stderr)
	if err != nil {
		return err
	}

	rawOut := strings.TrimSpace(*outputFlag)
	outBaseDir := cwd
	if rawOut == "" && hasManifest && strings.TrimSpace(manifest.Output) != "" {
		rawOut = strings.TrimSpace(manifest.Output)
		outBaseDir = manifestDir
	}
	if rawOut == "" {
		rawOut = defaultHydroBinaryName()
	}
	absOut := rawOut
	if !filepath.IsAbs(absOut) {
		absOut = filepath.Join(outBaseDir, absOut)
	}

	specs := make([]buildPluginSpec, 0, len(manifest.Plugins)+len(withSpecs))
	seen := make(map[string]struct{}, len(manifest.Plugins)+len(withSpecs))
	appendSpec := func(raw, baseDir string) error {
		spec, specErr := parseBuildPluginSpec(raw, baseDir)
		if specErr != nil {
			return specErr
		}
		if _, dup := seen[spec.ImportPath]; dup {
			return nil
		}
		seen[spec.ImportPath] = struct{}{}
		specs = append(specs, spec)
		return nil
	}
	for _, entry := range manifest.Plugins {
		if err := appendSpec(entry, manifestDir); err != nil {
			return err
		}
	}
	for _, raw := range withSpecs {
		if err := appendSpec(raw, cwd); err != nil {
			return err
		}
	}

	targetOS := strings.ToLower(strings.TrimSpace(*goosFlag))
	targetArch := strings.ToLower(strings.TrimSpace(*goarchFlag))
	if targetOS != "" && !validTargetIdent.MatchString(targetOS) {
		return fmt.Errorf("invalid --goos %q", *goosFlag)
	}
	if targetArch != "" && !validTargetIdent.MatchString(targetArch) {
		return fmt.Errorf("invalid --goarch %q", *goarchFlag)
	}

	if err := os.MkdirAll(filepath.Dir(absOut), 0o750); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	if err := runCustomBinaryBuild(customBuildOptions{
		GoBin:    goBin,
		Core:     coreSrc,
		Output:   absOut,
		Specs:    specs,
		TargetOS: targetOS,
		Arch:     targetArch,
	}, stderr); err != nil {
		return err
	}
	if stdout != nil {
		_, _ = fmt.Fprintf(stdout, "built %s\n", absOut)
	}
	return nil
}

func defaultHydroBinaryName() string {
	if runtime.GOOS == "windows" {
		return "hydro.exe"
	}
	return "hydro"
}

func resolveBuildCoreSource(goBin, coreDirFlag, coreVer, cwd string, stderr io.Writer) (buildCoreSource, error) {
	if strings.TrimSpace(coreDirFlag) != "" {
		dir, err := validateCoreCheckoutDir(coreDirFlag, cwd)
		if err != nil {
			return buildCoreSource{}, err
		}
		return buildCoreSource{Dir: dir}, nil
	}

	trimmedVer := strings.TrimSpace(coreVer)
	if trimmedVer == "" {
		if dir, err := validateCoreCheckoutDir(cwd, cwd); err == nil {
			return buildCoreSource{Dir: dir}, nil
		}
		trimmedVer = defaultCoreModuleVersion()
	}

	return downloadCoreModule(goBin, normalizeCoreModuleVersion(trimmedVer), stderr)
}

func defaultCoreModuleVersion() string {
	v := strings.TrimSpace(version)
	if v == "" || v == "dev" || strings.EqualFold(v, "unknown") {
		return "latest"
	}
	return normalizeCoreModuleVersion(v)
}

func normalizeCoreModuleVersion(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "latest" || strings.HasPrefix(trimmed, "v") {
		return trimmed
	}
	return "v" + trimmed
}

func validateCoreCheckoutDir(candidate, cwd string) (string, error) {
	resolved := strings.TrimSpace(candidate)
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(cwd, resolved)
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	modBytes, err := os.ReadFile(filepath.Join(abs, "go.mod")) // #nosec G304 -- user-selected core checkout directory
	if err != nil {
		return "", fmt.Errorf("read core go.mod: %w", err)
	}
	modPath := parseGoModModulePath(string(modBytes))
	if modPath != "github.com/hydrohq/hydrogo" {
		return "", fmt.Errorf("%s is not a HydroGo checkout (found module %q)", abs, modPath)
	}
	return abs, nil
}

func downloadCoreModule(goBin, coreVer string, stderr io.Writer) (buildCoreSource, error) {
	if coreVer == "" || !validModuleVer.MatchString(coreVer) {
		return buildCoreSource{}, fmt.Errorf("invalid --core version %q", coreVer)
	}
	dlDir, err := os.MkdirTemp("", "hydro-core-dl-*")
	if err != nil {
		return buildCoreSource{}, err
	}
	defer os.RemoveAll(dlDir)

	if err := os.WriteFile(filepath.Join(dlDir, "go.mod"), []byte("module hydro.build/dl\n\ngo 1.27.0\n"), 0o600); err != nil { // #nosec G703 -- private temp directory created by os.MkdirTemp
		return buildCoreSource{}, err
	}

	target := "github.com/hydrohq/hydrogo@" + coreVer
	outBytes, err := runGoToolOutput(goBin, dlDir, nil, stderr, "mod", "download", "-json", target)
	if err != nil {
		return buildCoreSource{}, fmt.Errorf("download HydroGo core %s: %w", coreVer, err)
	}
	var dl struct {
		Dir     string `json:"Dir"`
		Version string `json:"Version"`
		Error   string `json:"Error"`
	}
	if err := json.Unmarshal(outBytes, &dl); err != nil {
		return buildCoreSource{}, fmt.Errorf("parse go mod download output: %w", err)
	}
	if dl.Error != "" {
		return buildCoreSource{}, fmt.Errorf("download HydroGo core %s: %s", coreVer, dl.Error)
	}
	if strings.TrimSpace(dl.Dir) == "" {
		return buildCoreSource{}, fmt.Errorf("download HydroGo core %s returned empty directory", coreVer)
	}
	return buildCoreSource{Dir: dl.Dir, Version: dl.Version}, nil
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

	importPath, modVer, hasAt := strings.Cut(trimmed, "@")
	if !strings.Contains(importPath, "/") || strings.Contains(importPath, "..") || !validImportPath.MatchString(importPath) {
		return buildPluginSpec{}, fmt.Errorf("invalid Go module import path %q", importPath)
	}
	if hasAt {
		if modVer == "" || !validModuleVer.MatchString(modVer) {
			return buildPluginSpec{}, fmt.Errorf("invalid module version %q in %q", modVer, raw)
		}
	}
	return buildPluginSpec{
		ImportPath: importPath,
		Version:    modVer,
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

func buildTargetEnv(targetOS, targetArch string) []string {
	if targetOS == "" && targetArch == "" {
		return nil
	}
	env := os.Environ()
	if targetOS != "" {
		env = append(env, "GOOS="+targetOS)
	}
	if targetArch != "" {
		env = append(env, "GOARCH="+targetArch)
	}
	if (targetOS != "" && targetOS != runtime.GOOS) || (targetArch != "" && targetArch != runtime.GOARCH) {
		env = append(env, "CGO_ENABLED=0")
	}
	return env
}

func buildLDFlags(coreVer, goVer string, pluginImports []string) string {
	flags := []string{"-X", "main.customBuild=true"}
	if ver := strings.TrimPrefix(strings.TrimSpace(coreVer), "v"); ver != "" {
		flags = append(flags, "-X", "main.version="+ver)
	}
	if gv := strings.TrimSpace(goVer); gv != "" {
		flags = append(flags, "-X", "main.builtGoVersion="+gv)
	}
	if len(pluginImports) > 0 {
		sorted := append([]string(nil), pluginImports...)
		sort.Strings(sorted)
		flags = append(flags, "-X", "main.edition=custom", "-X", "main.builtPlugins="+strings.Join(sorted, ","))
	}
	return strings.Join(flags, " ")
}

func resolveGoToolchainVersion(goBin string) string {
	out, err := runGoToolOutput(goBin, "", nil, io.Discard, "env", "GOVERSION")
	if err == nil {
		if gv := strings.TrimSpace(string(out)); gv != "" {
			return gv
		}
	}
	return runtime.Version()
}

func runCustomBinaryBuild(opts customBuildOptions, stderr io.Writer) error {
	targetEnv := buildTargetEnv(opts.TargetOS, opts.Arch)
	goVer := resolveGoToolchainVersion(opts.GoBin)
	if len(opts.Specs) == 0 {
		args := []string{"build"}
		if ld := buildLDFlags(opts.Core.Version, goVer, nil); ld != "" {
			args = append(args, "-ldflags", ld)
		}
		args = append(args, "-o", opts.Output, "./cmd/hydro")
		return runGoTool(opts.GoBin, opts.Core.Dir, targetEnv, stderr, args...)
	}

	tmpDir, err := os.MkdirTemp("", "hydro-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	tmpMod := filepath.Join(tmpDir, "go.mod")
	tmpSum := filepath.Join(tmpDir, "go.sum")
	buildDir := opts.Core.Dir
	modFileArgs := []string{"-modfile=" + tmpMod}
	overlayPath := ""

	if needsStagedCoreCopy(opts.GoBin, opts.Core.Dir, opts.Core.Version) {
		stagedCore := filepath.Join(tmpDir, "core")
		if err := stageCoreBuildTree(opts.Core.Dir, stagedCore); err != nil {
			return fmt.Errorf("stage core source: %w", err)
		}
		buildDir = stagedCore
		tmpMod = filepath.Join(stagedCore, "go.mod")
		tmpSum = filepath.Join(stagedCore, "go.sum")
		modFileArgs = nil
	} else {
		modBytes, err := os.ReadFile(filepath.Join(opts.Core.Dir, "go.mod")) // #nosec G304 -- verified core go.mod
		if err != nil {
			return err
		}
		if err := os.WriteFile(tmpMod, modBytes, 0o600); err != nil { // #nosec G703 -- private temp build directory created by os.MkdirTemp
			return err
		}
		if sumBytes, err := os.ReadFile(filepath.Join(opts.Core.Dir, "go.sum")); err == nil { // #nosec G304 -- verified core go.sum
			if err := os.WriteFile(tmpSum, sumBytes, 0o600); err != nil { // #nosec G703 -- private temp build directory created by os.MkdirTemp
				return err
			}
		}
	}

	imports := make([]string, 0, len(opts.Specs))
	for _, spec := range opts.Specs {
		imports = append(imports, spec.ImportPath)
		if spec.LocalDir != "" {
			editArgs := append([]string{"mod", "edit"}, modFileArgs...)
			editArgs = append(editArgs,
				"-require="+spec.ImportPath+"@"+spec.Version,
				"-replace="+spec.ImportPath+"="+spec.LocalDir)
			if err := runGoTool(opts.GoBin, buildDir, nil, stderr, editArgs...); err != nil {
				return err
			}
		} else {
			target := spec.ImportPath
			if spec.Version != "" {
				target += "@" + spec.Version
			}
			getArgs := append([]string{"get"}, modFileArgs...)
			getArgs = append(getArgs, target)
			if err := runGoTool(opts.GoBin, buildDir, nil, stderr, getArgs...); err != nil {
				return err
			}
		}
	}

	genContent := []byte(renderPluginImportsGo(imports))
	if buildDir != opts.Core.Dir {
		genPath := filepath.Join(buildDir, "cmd", "hydro", "zz_hydro_plugins_gen.go")
		if err := os.WriteFile(genPath, genContent, 0o600); err != nil { // #nosec G703 -- staged private build directory
			return err
		}
	} else {
		genPath := filepath.Join(tmpDir, "zz_hydro_plugins_gen.go")
		if err := os.WriteFile(genPath, genContent, 0o600); err != nil {
			return err
		}
		overlay := struct {
			Replace map[string]string `json:"Replace"`
		}{
			Replace: map[string]string{
				filepath.Join(opts.Core.Dir, "cmd", "hydro", "zz_hydro_plugins_gen.go"): genPath,
			},
		}
		overlayBytes, err := json.Marshal(overlay)
		if err != nil {
			return err
		}
		overlayPath = filepath.Join(tmpDir, "overlay.json")
		if err := os.WriteFile(overlayPath, overlayBytes, 0o600); err != nil {
			return err
		}
	}

	buildArgs := []string{"build", "-mod=mod"}
	buildArgs = append(buildArgs, modFileArgs...)
	if overlayPath != "" {
		buildArgs = append(buildArgs, "-overlay="+overlayPath)
	}
	if ld := buildLDFlags(opts.Core.Version, goVer, imports); ld != "" {
		buildArgs = append(buildArgs, "-ldflags", ld)
	}
	buildArgs = append(buildArgs, "-o", opts.Output, "./cmd/hydro")
	return runGoTool(opts.GoBin, buildDir, targetEnv, stderr, buildArgs...)
}

func needsStagedCoreCopy(goBin, coreDir, resolvedVersion string) bool {
	if strings.TrimSpace(resolvedVersion) != "" {
		return true
	}
	out, err := runGoToolOutput(goBin, "", nil, io.Discard, "env", "GOMODCACHE")
	if err == nil {
		if cacheDir := strings.TrimSpace(string(out)); cacheDir != "" && isPathWithinDir(coreDir, cacheDir) {
			return true
		}
	}
	probe, err := os.CreateTemp(coreDir, ".hydro-write-check-*")
	if err != nil {
		return true
	}
	probeName := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probeName)
	return false
}

func isPathWithinDir(target, base string) bool {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func stageCoreBuildTree(srcDir, dstDir string) error {
	skipTop := map[string]bool{
		".git":       true,
		".github":    true,
		"admin":      true,
		"benchmarks": true,
		"examples":   true,
		"packages":   true,
		"tests":      true,
	}
	absSrc, err := filepath.Abs(srcDir)
	if err != nil {
		return err
	}
	return filepath.WalkDir(absSrc, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(absSrc, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dstDir, 0o750)
		}
		firstSeg := strings.SplitN(rel, string(filepath.Separator), 2)[0]
		if skipTop[firstSeg] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		return copyBuildFile(p, target)
	})
}

func copyBuildFile(src, dst string) error {
	in, err := os.Open(src) // #nosec G304 -- verified walk inside core build directory
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 G703 -- private staged build directory
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func runGoTool(goBin, dir string, env []string, stderr io.Writer, args ...string) error {
	_, err := runGoToolOutput(goBin, dir, env, stderr, args...)
	return err
}

func runGoToolOutput(goBin, dir string, env []string, stderr io.Writer, args ...string) ([]byte, error) {
	cmd := exec.Command(goBin, args...) // #nosec G204 G702 -- invokes validated go toolchain executable with structured args, no shell
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = env
	}
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	if err := cmd.Run(); err != nil {
		if stderr != nil {
			if stderrBuf.Len() > 0 {
				_, _ = stderr.Write(stderrBuf.Bytes())
			} else if stdoutBuf.Len() > 0 {
				_, _ = stderr.Write(stdoutBuf.Bytes())
			}
		}
		return nil, fmt.Errorf("go %s: %w", args[0], err)
	}
	return stdoutBuf.Bytes(), nil
}
