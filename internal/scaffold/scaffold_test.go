package scaffold

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

func TestEveryPresetScaffoldsAValidProject(t *testing.T) {
	for _, preset := range Presets() {
		t.Run(preset.Name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "site")
			if _, err := Create(Options{Dir: dir, Preset: preset.Name}); err != nil {
				t.Fatal(err)
			}
			types, err := contenttypes.LoadDir(filepath.Join(dir, "content-types"))
			if err != nil {
				t.Fatalf("content types do not load: %v", err)
			}
			if len(types) != len(preset.ContentTypes) {
				t.Fatalf("got %d content types, want %d", len(types), len(preset.ContentTypes))
			}
			cfg, err := config.Load(filepath.Join(dir, "config.yaml"), func(string) (string, bool) { return "", false }, config.Overrides{})
			if err != nil {
				t.Fatalf("config does not load: %v", err)
			}
			if len(cfg.Modules) != len(preset.Modules) {
				t.Fatalf("modules = %v, want %v", cfg.Modules, preset.Modules)
			}
			if len(cfg.Security.PublicAPIOrigins) == 0 {
				t.Fatal("scaffolded config allows no frontend origins; a local frontend cannot read the API")
			}
			if want := presetLocale(preset); cfg.I18N.DefaultLocale != want {
				t.Fatalf("default locale = %q, want %q", cfg.I18N.DefaultLocale, want)
			}
		})
	}
}

func TestSelectedPresetsIncludeValidExamplesAndOnboardingReadme(t *testing.T) {
	for _, name := range []string{"crm", "erp-lite", "commerce"} {
		t.Run(name, func(t *testing.T) {
			preset, err := Lookup(name)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(preset.Modules, "workflows") {
				t.Fatalf("preset %s modules = %v, want workflows enabled for sample workflow", name, preset.Modules)
			}
			dir := filepath.Join(t.TempDir(), "site")
			if _, err := Create(Options{Dir: dir, Preset: name}); err != nil {
				t.Fatal(err)
			}
			readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"## Optional modules", "hydro migrate --config config.yaml", "## Included examples", "dashboards/", "workflows/"} {
				if !strings.Contains(string(readme), want) {
					t.Errorf("README missing %q", want)
				}
			}
			dashboards, err := config.LoadDashboardsDir(filepath.Join(dir, "dashboards"))
			if err != nil {
				t.Fatalf("sample dashboards do not load: %v", err)
			}
			if len(dashboards) == 0 {
				t.Fatal("expected at least one sample dashboard")
			}
			defs, err := workflows.LoadDir(filepath.Join(dir, "workflows"))
			if err != nil {
				t.Fatalf("sample workflows do not load: %v", err)
			}
			if len(defs) == 0 {
				t.Fatal("expected at least one sample workflow")
			}
		})
	}
}

func TestPresetWorkflowFiltersMatchContentUpdatedPayload(t *testing.T) {
	cases := []struct {
		preset    string
		workflow  string
		field     string
		qualifies float64
		tooLow    float64
	}{
		{preset: "crm", workflow: "deal_approval", field: "amount", qualifies: 25000, tooLow: 5000},
		{preset: "erp-lite", workflow: "large_order_approval", field: "total", qualifies: 60000, tooLow: 10000},
	}
	// The payload built by cmd/hydro's AfterUpdate hook for content.updated.
	payload := func(collection, field string, value float64) map[string]any {
		return map[string]any{
			"event": map[string]any{
				"collection": collection,
				"id":         "rec-1",
				"version":    1,
				"data":       map[string]any{field: value},
			},
		}
	}
	for _, tc := range cases {
		t.Run(tc.preset, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "site")
			if _, err := Create(Options{Dir: dir, Preset: tc.preset}); err != nil {
				t.Fatal(err)
			}
			defs, err := workflows.LoadDir(filepath.Join(dir, "workflows"))
			if err != nil {
				t.Fatal(err)
			}
			var when string
			for _, def := range defs {
				if def.ID == tc.workflow {
					when = def.Steps[0].When
				}
			}
			if when == "" {
				t.Fatalf("workflow %s with filter condition not found", tc.workflow)
			}
			collection := "deals"
			if tc.preset == "erp-lite" {
				collection = "sales_orders"
			}
			ok, err := workflows.EvalCondition(when, payload(collection, tc.field, tc.qualifies))
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				t.Fatalf("content.updated with %s=%v should match %q", tc.field, tc.qualifies, when)
			}
			ok, err = workflows.EvalCondition(when, payload(collection, tc.field, tc.tooLow))
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				t.Fatalf("content.updated with %s=%v should not match %q", tc.field, tc.tooLow, when)
			}
			// Manual trigger keeps using the flat event.amount value.
			manual, err := workflows.EvalCondition(when, map[string]any{
				"event": map[string]any{"amount": tc.qualifies},
			})
			if err != nil || !manual {
				t.Fatalf("manual trigger should match: ok=%v err=%v", manual, err)
			}
		})
	}
}

func TestReadmeDisabledModulesMatchPreset(t *testing.T) {
	optional := []string{"commerce", "workflows", "realtime", "search", "push", "analytics", "ai", "forms", "ledger"}
	for _, name := range []string{"crm", "erp-lite", "commerce"} {
		t.Run(name, func(t *testing.T) {
			preset, err := Lookup(name)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(t.TempDir(), "site")
			if _, err := Create(Options{Dir: dir, Preset: name}); err != nil {
				t.Fatal(err)
			}
			readmeBytes, err := os.ReadFile(filepath.Join(dir, "README.md"))
			if err != nil {
				t.Fatal(err)
			}
			readme := string(readmeBytes)
			line := ""
			for _, l := range strings.Split(readme, "\n") {
				if strings.Contains(l, "stay off until") {
					line = l
					break
				}
			}
			if line == "" {
				t.Fatal("README missing disabled modules line")
			}
			for _, mod := range optional {
				enabled := slices.Contains(preset.Modules, mod)
				mentioned := strings.Contains(line, mod)
				if enabled && mentioned {
					t.Errorf("README lists enabled module %q as off: %s", mod, line)
				}
				if !enabled && !mentioned {
					t.Errorf("README does not list disabled module %q: %s", mod, line)
				}
			}
		})
	}
}

func TestCreateWritesAnE2EHarness(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if _, err := Create(Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		filepath.Join(dir, "AGENTS.md"),
		filepath.Join(dir, "CLAUDE.md"),
		filepath.Join(dir, ".mcp.json"),
		filepath.Join(dir, ".agents", "skills", "hydrogo-schemas", "SKILL.md"),
		filepath.Join(dir, ".agents", "skills", "hydrogo-api-and-sdk", "SKILL.md"),
		filepath.Join(dir, ".agents", "skills", "hydrogo-auth-and-security", "SKILL.md"),
		filepath.Join(dir, ".agents", "skills", "hydrogo-databases-and-deploy", "SKILL.md"),
		filepath.Join(dir, ".agents", "skills", "hydrogo-mcp-and-testing", "SKILL.md"),
		filepath.Join(dir, "e2e", "package.json"),
		filepath.Join(dir, "e2e", "playwright.config.ts"),
		filepath.Join(dir, "e2e", "README.md"),
		filepath.Join(dir, "e2e", "generated", "content", ".gitkeep"),
		filepath.Join(dir, "e2e", "custom", ".gitkeep"),
	} {
		if _, err := os.Stat(want); err != nil {
			t.Fatalf("expected %s to exist: %v", want, err)
		}
	}
	mcpRaw, err := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mcpCfg struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(mcpRaw, &mcpCfg); err != nil {
		t.Fatalf(".mcp.json invalid JSON: %v", err)
	}
	if mcpCfg.MCPServers["hydrogo"].Command != "hydro" {
		t.Fatalf("unexpected mcp command: %+v", mcpCfg.MCPServers)
	}
	pkg, err := os.ReadFile(filepath.Join(dir, "e2e", "package.json"))
	if err != nil || !strings.Contains(string(pkg), "@playwright/test") {
		t.Fatalf("e2e/package.json missing @playwright/test: %v", err)
	}
}

func TestCreateRefusesToOverwriteExistingE2EDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "e2e"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(Options{Dir: dir}); err == nil {
		t.Fatal("expected an error when e2e/ already exists")
	}
}

func TestCreateRefusesToOverwrite(t *testing.T) {
	dir := t.TempDir()
	if _, err := Create(Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("custom"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(Options{Dir: dir}); err == nil {
		t.Fatal("expected an error when config.yaml already exists")
	}
	got, _ := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if string(got) != "custom" {
		t.Fatal("existing config was modified")
	}
}

func TestUnknownPreset(t *testing.T) {
	if _, err := Create(Options{Dir: t.TempDir(), Preset: "nope"}); err == nil {
		t.Fatal("expected unknown preset error")
	}
}

func TestStarterIsRejected(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	_, err := Create(Options{Dir: dir, Preset: "blog", Starter: "sveltekit"})
	if err == nil || !strings.Contains(err.Error(), "frontend starters") {
		t.Fatalf("expected frontend starter rejection, got %v", err)
	}
}

func TestCRMPresetLogsAdminWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "crm")
	if _, err := Create(Options{Dir: dir, Preset: "crm"}); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if err != nil || !strings.Contains(string(body), "log_request_bodies: true") {
		t.Fatalf("the crm config must log admin writes: %v\n%s", err, body)
	}
}

func TestWriteAgentWorkspaceRespectsForceFlag(t *testing.T) {
	dir := t.TempDir()
	custom := "# custom agent instructions\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	written, err := InitAgentWorkspace(dir, "blog", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) == 0 {
		t.Fatal("expected missing skill files to be written")
	}
	got, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || string(got) != custom {
		t.Fatalf("expected custom AGENTS.md preserved without force, got %q (err=%v)", got, err)
	}
	if _, err := InitAgentWorkspace(dir, "blog", true); err != nil {
		t.Fatal(err)
	}
	refreshed, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || !strings.Contains(string(refreshed), "preset: `blog`") {
		t.Fatalf("expected AGENTS.md overwritten with force=true, got %q (err=%v)", refreshed, err)
	}
}
