package main

import (
	"bytes"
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

	out, err := exec.Command(outBin, "version").CombinedOutput()
	if err != nil {
		t.Fatalf("custom binary version failed: %v\n%s", err, string(out))
	}
	if strings.TrimSpace(string(out)) == "" {
		t.Fatal("expected non-empty version output from custom binary")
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
