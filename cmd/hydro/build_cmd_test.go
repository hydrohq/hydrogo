package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseBuildPluginSpecAndRender(t *testing.T) {
	cwd := t.TempDir()
	pluginDir := filepath.Join(cwd, "my-plugin")
	if err := os.MkdirAll(pluginDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "go.mod"), []byte("module example.com/my-plugin\n\ngo 1.27.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	localSpec, err := parseBuildPluginSpec("./my-plugin", cwd)
	if err != nil {
		t.Fatal(err)
	}
	if localSpec.ImportPath != "example.com/my-plugin" || localSpec.LocalDir != pluginDir {
		t.Fatalf("unexpected local spec: %+v", localSpec)
	}

	remoteSpec, err := parseBuildPluginSpec("github.com/acme/hydro-hooks@v1.2.3", cwd)
	if err != nil {
		t.Fatal(err)
	}
	if remoteSpec.ImportPath != "github.com/acme/hydro-hooks" || remoteSpec.Version != "v1.2.3" {
		t.Fatalf("unexpected remote spec: %+v", remoteSpec)
	}

	for _, bad := range []string{"", "bad;rm", "nopath", "github.com/a/../b", "github.com/acme/mod@"} {
		if _, err := parseBuildPluginSpec(bad, cwd); err == nil {
			t.Fatalf("expected error for invalid spec %q", bad)
		}
	}

	rendered := renderPluginImportsGo([]string{"github.com/zeta/plugin", "github.com/alpha/plugin"})
	if !strings.Contains(rendered, `"github.com/alpha/plugin"`) || strings.Index(rendered, "alpha") > strings.Index(rendered, "zeta") {
		t.Fatalf("unexpected rendered imports:\n%s", rendered)
	}
}

func TestBuildCommandRejectsNonCoreDirAndBuildsLocalPlugin(t *testing.T) {
	nonCore := t.TempDir()
	var stdout, stderr bytes.Buffer
	if err := buildCommand([]string{"--core-dir=" + nonCore}, &stdout, &stderr); err == nil {
		t.Fatal("expected error for directory without HydroGo go.mod")
	}

	// Find repository root from cmd/hydro test working directory.
	coreDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	// Create a local plugin module that imports github.com/hydrohq/hydrogo.
	pluginDir := t.TempDir()
	pluginGoMod := "module example.com/testplugin\n\ngo 1.27.0\n\nrequire github.com/hydrohq/hydrogo v0.0.0\nreplace github.com/hydrohq/hydrogo => " + coreDir + "\n"
	if err := os.WriteFile(filepath.Join(pluginDir, "go.mod"), []byte(pluginGoMod), 0o600); err != nil {
		t.Fatal(err)
	}
	pluginGo := `package testplugin

import (
	"context"
	"github.com/hydrohq/hydrogo"
)

func init() {
	hydrogo.Register(func(app *hydrogo.App) {
		app.OnBeforeMemberRegister(func(context.Context, *hydrogo.MemberRegisterEvent) error {
			return nil
		})
	})
}
`
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.go"), []byte(pluginGo), 0o600); err != nil {
		t.Fatal(err)
	}

	binName := "custom-hydro"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	outBin := filepath.Join(t.TempDir(), binName)
	stdout.Reset()
	stderr.Reset()
	if err := buildCommand([]string{"--core-dir=" + coreDir, "--with=" + pluginDir, "--output=" + outBin}, &stdout, &stderr); err != nil {
		t.Fatalf("buildCommand failed: %v\nstderr:\n%s", err, stderr.String())
	}

	var info struct {
		Version string   `json:"version"`
		Edition string   `json:"edition"`
		Plugins []string `json:"plugins"`
	}
	verOut, err := exec.Command(outBin, "version", "--json").CombinedOutput()
	if err != nil {
		t.Fatalf("custom binary version --json failed: %v\n%s", err, string(verOut))
	}
	if err := json.Unmarshal(verOut, &info); err != nil {
		t.Fatalf("parse custom version --json: %v\n%s", err, string(verOut))
	}
	if info.Version == "" || info.Edition != "custom" || len(info.Plugins) != 1 || info.Plugins[0] != "example.com/testplugin" {
		t.Fatalf("unexpected custom binary version info: %+v", info)
	}
}

func TestBuildCommandManifestLoadingAndOverrides(t *testing.T) {
	projectDir := t.TempDir()
	coreDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(projectDir, "plugins", "myhook")
	if err := os.MkdirAll(pluginDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "go.mod"), []byte("module example.com/myhook\n\ngo 1.27.0\n\nrequire github.com/hydrohq/hydrogo v0.0.0\nreplace github.com/hydrohq/hydrogo => "+coreDir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.go"), []byte("package myhook\nimport \"github.com/hydrohq/hydrogo\"\nfunc init() { hydrogo.Register(func(*hydrogo.App) {}) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	outRel := "./bin/custom-hydro"
	if runtime.GOOS == "windows" {
		outRel += ".exe"
	}
	manifestPath := filepath.Join(projectDir, buildManifestFileName)
	manifestBody := "output: " + outRel + "\nplugins:\n  - ./plugins/myhook\n"
	if err := os.WriteFile(manifestPath, []byte(manifestBody), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := buildCommand([]string{"--manifest=" + manifestPath, "--core-dir=" + coreDir}, &stdout, &stderr); err != nil {
		t.Fatalf("buildCommand with manifest failed: %v\nstderr:\n%s", err, stderr.String())
	}

	expectedBin := filepath.Join(projectDir, filepath.FromSlash(outRel))
	if _, err := os.Stat(expectedBin); err != nil {
		t.Fatalf("expected built binary at %s: %v", expectedBin, err)
	}
	out, err := exec.Command(expectedBin, "version", "--json").CombinedOutput()
	if err != nil {
		t.Fatalf("version --json failed: %v\n%s", err, string(out))
	}
	var info versionInfo
	if err := json.Unmarshal(out, &info); err != nil {
		t.Fatalf("unmarshal versionInfo: %v", err)
	}
	if !info.CustomBuild || info.BuiltGoVersion == "" || info.Edition != "custom" || len(info.Plugins) != 1 || info.Plugins[0] != "example.com/myhook" {
		t.Fatalf("unexpected manifest versionInfo: %+v", info)
	}

	// Reject invalid --core and --goos values cleanly.
	if err := buildCommand([]string{"--core=v1.0.0;rm"}, &stdout, &stderr); err == nil {
		t.Fatal("expected error for invalid --core version")
	}
	if err := buildCommand([]string{"--goos=bad-os"}, &stdout, &stderr); err == nil {
		t.Fatal("expected error for invalid --goos")
	}
}

func TestResolveGoBinary(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	exeName := "go"
	if runtime.GOOS == "windows" {
		exeName = "go.exe"
	}
	fakeGo := filepath.Join(binDir, exeName)
	if err := os.WriteFile(fakeGo, []byte("#!/bin/sh\necho go1.27.5\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	noLook := func(string) (string, error) { return "", os.ErrNotExist }
	noHome := func() (string, error) { return tmp, nil }

	// Explicit file path wins.
	got, err := resolveGoBinaryWith(fakeGo, "", noLook, os.Stat, runtime.GOOS, noHome)
	if err != nil || got != fakeGo {
		t.Fatalf("explicit go path = %q err=%v, want %q", got, err, fakeGo)
	}

	// Explicit parent / root folder resolves bin/go cleanly.
	gotDir, err := resolveGoBinaryWith(tmp, "", noLook, os.Stat, runtime.GOOS, noHome)
	if err != nil || gotDir != fakeGo {
		t.Fatalf("explicit dir = %q err=%v, want %q", gotDir, err, fakeGo)
	}

	// HYDRO_GO_BIN env fallback works when flag is omitted.
	gotEnv, err := resolveGoBinaryWith("", fakeGo, noLook, os.Stat, runtime.GOOS, noHome)
	if err != nil || gotEnv != fakeGo {
		t.Fatalf("env go path = %q err=%v, want %q", gotEnv, err, fakeGo)
	}

	// Missing Go everywhere yields clear actionable error.
	emptyStat := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	if _, err := resolveGoBinaryWith("", "", noLook, emptyStat, runtime.GOOS, noHome); err == nil || !strings.Contains(err.Error(), "--go-bin") {
		t.Fatalf("expected actionable missing-go error, got %v", err)
	}
}

func TestIsPathWithinDirAndStagedBuild(t *testing.T) {
	base := filepath.Join(t.TempDir(), "modcache")
	sub := filepath.Join(base, "github.com", "hydrohq", "hydrogo@v0.15.1")
	outside := filepath.Join(t.TempDir(), "other")
	if !isPathWithinDir(sub, base) {
		t.Fatalf("expected %q to be within %q", sub, base)
	}
	if isPathWithinDir(outside, base) {
		t.Fatalf("expected %q not to be within %q", outside, base)
	}

	coreDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goBin, err := resolveGoBinary("")
	if err != nil {
		t.Fatalf("resolveGoBinary: %v", err)
	}

	// Simulate an immutable GOMODCACHE-like source by passing a non-empty resolved version
	// so runCustomBinaryBuild stages a writable build copy instead of applying -overlay.
	pluginDir := t.TempDir()
	pluginGoMod := "module example.com/stagedplugin\n\ngo 1.27.0\n\nrequire github.com/hydrohq/hydrogo v0.15.1\n"
	if err := os.WriteFile(filepath.Join(pluginDir, "go.mod"), []byte(pluginGoMod), 0o600); err != nil {
		t.Fatal(err)
	}
	pluginGo := "package stagedplugin\nimport \"github.com/hydrohq/hydrogo\"\nfunc init() { hydrogo.Register(func(*hydrogo.App) {}) }\n"
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.go"), []byte(pluginGo), 0o600); err != nil {
		t.Fatal(err)
	}

	binName := "staged-hydro"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	outBin := filepath.Join(t.TempDir(), binName)
	var stderr bytes.Buffer
	if err := runCustomBinaryBuild(customBuildOptions{
		GoBin:  goBin,
		Core:   buildCoreSource{Dir: coreDir, Version: "v0.15.1"},
		Output: outBin,
		Specs: []buildPluginSpec{
			{ImportPath: "example.com/stagedplugin", Version: "v0.0.0", LocalDir: pluginDir},
		},
	}, &stderr); err != nil {
		t.Fatalf("staged runCustomBinaryBuild failed: %v\n%s", err, stderr.String())
	}

	verOut, err := exec.Command(outBin, "version", "--json").CombinedOutput()
	if err != nil {
		t.Fatalf("staged binary version --json failed: %v\n%s", err, string(verOut))
	}
	var info versionInfo
	if err := json.Unmarshal(verOut, &info); err != nil {
		t.Fatalf("parse staged version --json: %v", err)
	}
	if !info.CustomBuild || info.Edition != "custom" || info.Version != "0.15.1" || len(info.Plugins) != 1 || info.Plugins[0] != "example.com/stagedplugin" {
		t.Fatalf("unexpected staged custom binary versionInfo: %+v", info)
	}
}
