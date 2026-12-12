package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginNewAndListCommands(t *testing.T) {
	projectDir := t.TempDir()
	prevDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prevDir) })

	coreDir := filepath.Clean(filepath.Join(prevDir, "..", ".."))
	if _, statErr := os.Stat(filepath.Join(coreDir, "go.mod")); statErr != nil {
		// In case prevDir IS already repository root.
		if _, rootErr := os.Stat(filepath.Join(prevDir, "go.mod")); rootErr == nil {
			coreDir = prevDir
		}
	}

	var stdout, stderr bytes.Buffer
	if err := pluginCommand([]string{"new", "vip-rules", "--core=v0.12.0"}, &stdout, &stderr); err != nil {
		t.Fatalf("plugin new vip-rules failed: %v\nstderr:\n%s", err, stderr.String())
	}

	for _, rel := range []string{
		"hydro.build.yaml",
		"plugins/vip-rules/go.mod",
		"plugins/vip-rules/plugin.go",
		"plugins/vip-rules/plugin_test.go",
	} {
		if _, err := os.Stat(filepath.Join(projectDir, rel)); err != nil {
			t.Fatalf("missing generated file %s: %v", rel, err)
		}
	}

	// Verify generated plugin_test.go compiles and passes when pointed to local core checkout.
	goModPath := filepath.Join(projectDir, "plugins", "vip-rules", "go.mod")
	modBytes, err := os.ReadFile(goModPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goModPath, append(modBytes, []byte("\nreplace github.com/hydrohq/hydrogo => "+coreDir+"\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	testCmd := exec.Command("go", "test", "-mod=mod", "-count=1", "./...")
	testCmd.Dir = filepath.Join(projectDir, "plugins", "vip-rules")
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("generated plugin test failed: %v\n%s", err, string(out))
	}

	// Adding a second plugin appends to hydro.build.yaml without losing the first.
	stdout.Reset()
	if err := pluginCommand([]string{"new", "erp-sync", "--core=v0.12.0"}, &stdout, &stderr); err != nil {
		t.Fatalf("plugin new erp-sync failed: %v", err)
	}
	m, err := loadBuildManifest(filepath.Join(projectDir, buildManifestFileName))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Plugins) != 2 || m.Plugins[0] != "./plugins/vip-rules" || m.Plugins[1] != "./plugins/erp-sync" {
		t.Fatalf("unexpected manifest plugins: %+v", m)
	}

	// Duplicate directory and invalid names are rejected.
	if err := pluginCommand([]string{"new", "vip-rules"}, &stdout, &stderr); err == nil {
		t.Fatal("expected duplicate plugin directory error")
	}
	if err := pluginCommand([]string{"new", "BAD NAME"}, &stdout, &stderr); err == nil {
		t.Fatal("expected invalid plugin name error")
	}

	// `hydro plugin list` displays manifest plugins.
	stdout.Reset()
	if err := pluginCommand([]string{"list"}, &stdout, &stderr); err != nil {
		t.Fatalf("plugin list failed: %v", err)
	}
	listed := stdout.String()
	if !strings.Contains(listed, "./plugins/vip-rules") || !strings.Contains(listed, "./plugins/erp-sync") {
		t.Fatalf("plugin list output missing entries:\n%s", listed)
	}
}
