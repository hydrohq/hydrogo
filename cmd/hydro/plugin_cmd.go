package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

var validPluginName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,48}$`)

func pluginCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: hydro plugin <new|list> ...")
	}
	switch args[0] {
	case "new":
		return pluginNewCommand(args[1:], stdout, stderr)
	case "list":
		return pluginListCommand(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown plugin subcommand %q (expected new or list)", args[0])
	}
}

func pluginNewCommand(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("plugin new", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dirFlag := fs.String("dir", "", "target plugin directory (defaults to plugins/<name>)")
	moduleFlag := fs.String("module", "", "Go module import path (defaults to <project>/plugins/<name>)")
	coreVerFlag := fs.String("core", "", "HydroGo version to require (defaults to running version)")

	var positional []string
	rest := args
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(positional) != 1 {
		return errors.New("usage: hydro plugin new <name> [--dir PATH] [--module PATH] [--core VERSION]")
	}
	name := strings.TrimSpace(positional[0])
	if !validPluginName.MatchString(name) {
		return fmt.Errorf("invalid plugin name %q (must match ^[a-z][a-z0-9_-]{0,48}$)", name)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	targetRel := strings.TrimSpace(*dirFlag)
	if targetRel == "" {
		targetRel = filepath.Join("plugins", name)
	}
	targetDir := targetRel
	if !filepath.IsAbs(targetDir) {
		targetDir = filepath.Join(cwd, targetDir)
	}
	if _, statErr := os.Stat(targetDir); statErr == nil {
		return fmt.Errorf("plugin directory already exists: %s", targetDir)
	} else if !os.IsNotExist(statErr) {
		return statErr
	}

	modPath := strings.TrimSpace(*moduleFlag)
	if modPath == "" {
		projectSlug := sanitizeGoModuleSegment(filepath.Base(cwd))
		if projectSlug == "" {
			projectSlug = "hydroapp"
		}
		modPath = fmt.Sprintf("example.com/%s/plugins/%s", projectSlug, name)
	}
	if !strings.Contains(modPath, "/") || strings.Contains(modPath, "..") || !validImportPath.MatchString(modPath) {
		return fmt.Errorf("invalid Go module path %q", modPath)
	}

	coreVer := strings.TrimSpace(*coreVerFlag)
	if coreVer == "" {
		coreVer = defaultPluginCoreVersion()
	} else {
		coreVer = normalizeCoreModuleVersion(coreVer)
	}
	if !validModuleVer.MatchString(coreVer) {
		return fmt.Errorf("invalid --core version %q", coreVer)
	}

	pkgName := strings.ReplaceAll(name, "-", "_")
	if err := os.MkdirAll(targetDir, 0o750); err != nil {
		return fmt.Errorf("create plugin directory: %w", err)
	}

	goModBody := fmt.Sprintf("module %s\n\ngo 1.27.0\n\nrequire github.com/hydrohq/hydrogo %s\n", modPath, coreVer)
	if err := os.WriteFile(filepath.Join(targetDir, "go.mod"), []byte(goModBody), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(targetDir, "plugin.go"), []byte(renderPluginTemplate(pkgName, name)), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(targetDir, "plugin_test.go"), []byte(renderPluginTestTemplate(pkgName, name)), 0o600); err != nil {
		return err
	}

	manifestEntry := targetRel
	if rel, relErr := filepath.Rel(cwd, targetDir); relErr == nil && !strings.HasPrefix(rel, "..") {
		manifestEntry = rel
	}
	defaultOut := "./bin/hydro"
	if runtime.GOOS == "windows" {
		defaultOut = "./bin/hydro.exe"
	}
	manifestPath := filepath.Join(cwd, buildManifestFileName)
	if err := upsertManifestPlugin(manifestPath, coreVer, defaultOut, manifestEntry); err != nil {
		return fmt.Errorf("update %s: %w", buildManifestFileName, err)
	}

	if stdout != nil {
		fmt.Fprintf(stdout, "Created HydroGo plugin %q (%s) in %s\n", name, modPath, targetDir)
		fmt.Fprintf(stdout, "Registered in %s\n\nNext steps:\n", manifestPath)
		fmt.Fprintf(stdout, "  cd %s && go mod tidy && go test ./...\n", targetRel)
		fmt.Fprintln(stdout, "  hydro build     # compile custom single binary from hydro.build.yaml")
		fmt.Fprintln(stdout, "  hydro dev       # auto-build and start dev server with your plugin")
	}
	return nil
}

func pluginListCommand(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("plugin list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}

	compiled := parseBuiltPluginsList(builtPlugins)
	if stdout != nil {
		fmt.Fprintf(stdout, "Binary edition: %s (v%s)\n", edition, version)
		if len(compiled) == 0 {
			fmt.Fprintln(stdout, "Compiled plugins: (none)")
		} else {
			fmt.Fprintln(stdout, "Compiled plugins:")
			for _, p := range compiled {
				fmt.Fprintf(stdout, "  - %s\n", p)
			}
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	manifestPath, manifest, hasManifest, err := resolveBuildManifest("", cwd)
	if err != nil {
		return err
	}
	if stdout != nil {
		if !hasManifest {
			fmt.Fprintf(stdout, "Build manifest (%s): not found in current directory\n", buildManifestFileName)
		} else {
			fmt.Fprintf(stdout, "Build manifest (%s, core=%s, output=%s):\n", manifestPath, manifest.Core, manifest.Output)
			if len(manifest.Plugins) == 0 {
				fmt.Fprintln(stdout, "  (no plugins declared)")
			} else {
				for _, p := range manifest.Plugins {
					fmt.Fprintf(stdout, "  - %s\n", p)
				}
			}
		}
	}
	return nil
}

func defaultPluginCoreVersion() string {
	v := strings.TrimSpace(version)
	if v == "" || v == "dev" || strings.EqualFold(v, "unknown") {
		return "v0.12.0"
	}
	return normalizeCoreModuleVersion(v)
}

func sanitizeGoModuleSegment(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '.' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}

func renderPluginTemplate(pkgName, pluginName string) string {
	actionName := pkgName + ".handle"
	return fmt.Sprintf(`package %s

import (
	"context"
	"net/http"

	"github.com/hydrohq/hydrogo"
)

func init() {
	hydrogo.Register(func(app *hydrogo.App) {
		if err := Register(app); err != nil {
			panic(err)
		}
	})
}

// Register wires hooks, custom HTTP endpoints, and durable workflow actions for %s.
func Register(app *hydrogo.App) error {
	// 1. Synchronous record gate (optional): fail closed with hydrogo.Unprocessable or Forbidden.
	app.OnBeforeRecordCreate("*", func(_ context.Context, e *hydrogo.RecordEvent) error {
		return nil
	})

	// 2. Authenticated custom HTTP endpoint using *hydrogo.Runtime.
	if err := app.Route("GET /api/v1/custom/%s/ping", hydrogo.RequireMember(), func(w http.ResponseWriter, r *http.Request) {
		m, _ := hydrogo.MemberFromContext(r.Context())
		rt, _ := hydrogo.RuntimeFromContext(r.Context())
		hydrogo.WriteData(w, http.StatusOK, map[string]any{
			"plugin":  %q,
			"member":  m.Email,
			"has_rt":  rt != nil,
		}, nil)
	}); err != nil {
		return err
	}

	// 3. Durable workflow Go step invoked via action: go.handler / handler: %s.
	return app.WorkflowAction(%q, func(ctx context.Context, rt *hydrogo.Runtime, input map[string]any) (map[string]any, error) {
		if rt != nil {
			rt.Logger().InfoContext(ctx, "executed plugin workflow step", "plugin", %q)
		}
		return map[string]any{"ok": true, "input": input}, nil
	})
}
`, pkgName, pluginName, pluginName, pluginName, actionName, actionName, pluginName)
}

func toExportedIdent(raw string) string {
	var b strings.Builder
	upperNext := true
	for _, r := range raw {
		if r == '-' || r == '_' {
			upperNext = true
			continue
		}
		if upperNext && r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		upperNext = false
		b.WriteRune(r)
	}
	return b.String()
}

func renderPluginTestTemplate(pkgName, pluginName string) string {
	actionName := pkgName + ".handle"
	ident := toExportedIdent(pluginName)
	return fmt.Sprintf(`package %s

import (
	"net/http"
	"testing"

	"github.com/hydrohq/hydrogo/hydrotest"
)

func Test%sPlugin(t *testing.T) {
	h := hydrotest.New(t)
	h.MustRegister(t, Register)

	if unauth := h.DoRoute(t, http.MethodGet, "/api/v1/custom/%s/ping", nil); unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %%d, want 401", unauth.Code)
	}
	authed := h.DoRoute(t, http.MethodGet, "/api/v1/custom/%s/ping", nil, hydrotest.AsMember("mem_1", "member@example.com"))
	if authed.Code != http.StatusOK {
		t.Fatalf("authenticated status = %%d: %%s", authed.Code, authed.Body.String())
	}

	out, err := h.RunWorkflowAction(t, %q, map[string]any{"hello": "world"})
	if err != nil {
		t.Fatalf("workflow action error: %%v", err)
	}
	if out["ok"] != true {
		t.Fatalf("unexpected output: %%v", out)
	}
}
`, pkgName, ident, pluginName, pluginName, actionName)
}
