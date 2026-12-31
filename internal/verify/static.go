// Package verify provides static auditing and zero-Node live contract testing
// for any HydroGo project (content-types, workflows, dashboards, and i18n).
package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/workflows"
	"gopkg.in/yaml.v3"
)

// Severity classifies a static audit finding.
type Severity string

const (
	SeverityError Severity = "error"
	SeverityWarn  Severity = "warn"
)

// Finding describes one static audit issue.
type Finding struct {
	Severity Severity `json:"severity"`
	Rule     string   `json:"rule"`
	Target   string   `json:"target"`
	Message  string   `json:"message"`
}

// StaticReport summarizes static checks across a project.
type StaticReport struct {
	ContentTypes int       `json:"content_types"`
	Workflows    int       `json:"workflows"`
	Dashboards   int       `json:"dashboards"`
	Errors       int       `json:"errors"`
	Warnings     int       `json:"warnings"`
	Findings     []Finding `json:"findings,omitempty"`
}

// ProjectOptions specifies directories/config to inspect.
type ProjectOptions struct {
	ConfigPath      string
	ContentTypesDir string
	WorkflowsDir    string
	DashboardsDir   string
}

type projectConfigFile struct {
	ContentTypesDir string          `yaml:"content_types_dir"`
	WorkflowsDir    string          `yaml:"workflows_dir"`
	DashboardsDir   string          `yaml:"dashboards_dir"`
	I18N            config.I18N     `yaml:"i18n"`
	AdminApp        config.AdminApp `yaml:"admin_app"`
}

// AuditProject validates content types, workflows, dashboards, security/UX
// guardrails, and i18n completeness without starting a database or server.
func AuditProject(opts ProjectOptions) (StaticReport, []contenttypes.Definition, error) {
	var report StaticReport
	var cfg projectConfigFile
	cfgFile := strings.TrimSpace(opts.ConfigPath)
	if cfgFile != "" {
		raw, err := os.ReadFile(cfgFile) // #nosec G304 -- user-provided --config path
		if err != nil {
			return report, nil, err
		}
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return report, nil, fmt.Errorf("parse config %s: %w", cfgFile, err)
		}
	}

	resolveDir := func(explicit, configured, fallback string) string {
		if d := strings.TrimSpace(explicit); d != "" {
			return d
		}
		d := strings.TrimSpace(configured)
		if d == "" {
			d = fallback
		}
		if !filepath.IsAbs(d) && cfgFile != "" {
			cand := filepath.Join(filepath.Dir(cfgFile), d)
			if info, err := os.Stat(cand); err == nil && info.IsDir() {
				return cand
			}
		}
		return d
	}

	ctDir := resolveDir(opts.ContentTypesDir, cfg.ContentTypesDir, "content-types")
	wfDir := resolveDir(opts.WorkflowsDir, cfg.WorkflowsDir, "workflows")
	dashDir := resolveDir(opts.DashboardsDir, cfg.DashboardsDir, "dashboards")

	addFinding := func(sev Severity, rule, target, msg string) {
		report.Findings = append(report.Findings, Finding{
			Severity: sev,
			Rule:     rule,
			Target:   target,
			Message:  msg,
		})
		if sev == SeverityError {
			report.Errors++
		} else {
			report.Warnings++
		}
	}

	var defs []contenttypes.Definition
	if info, err := os.Stat(ctDir); err == nil && info.IsDir() {
		loaded, err := contenttypes.LoadDir(ctDir)
		if err != nil {
			addFinding(SeverityError, "content_types.invalid", ctDir, err.Error())
		} else {
			defs = loaded
		}
	}
	report.ContentTypes = len(defs)

	byID := make(map[string]contenttypes.Definition, len(defs))
	for _, d := range defs {
		byID[d.ID] = d
	}

	// Cross-type schema validation (rollups, conversions).
	if len(defs) > 0 {
		if _, err := contenttypes.Schemas(defs); err != nil {
			addFinding(SeverityError, "content_types.schema_links", ctDir, err.Error())
		}
	}

	// Workflows validation.
	if info, err := os.Stat(wfDir); err == nil && info.IsDir() {
		wfDefs, err := workflows.LoadDir(wfDir)
		if err != nil {
			addFinding(SeverityError, "workflows.invalid", wfDir, err.Error())
		} else {
			report.Workflows = len(wfDefs)
		}
	}

	// Dashboards validation & cross-references.
	var dashboards []config.DashboardConfig
	if info, err := os.Stat(dashDir); err == nil && info.IsDir() {
		fromDir, err := config.LoadDashboardsDir(dashDir)
		if err != nil {
			addFinding(SeverityError, "dashboards.invalid", dashDir, err.Error())
		} else {
			dashboards = append(dashboards, fromDir...)
		}
	}
	for _, d := range cfg.AdminApp.Dashboards {
		dashboards = append(dashboards, config.NormalizeDashboard(d))
	}
	report.Dashboards = len(dashboards)
	for _, dash := range dashboards {
		for _, w := range dash.Widgets {
			if strings.TrimSpace(w.Collection) == "" {
				continue
			}
			def, ok := byID[w.Collection]
			if !ok {
				addFinding(SeverityError, "dashboard.unknown_collection", dash.ID+"."+w.ID, fmt.Sprintf("references unknown collection %q", w.Collection))
				continue
			}
			if w.Field != "" {
				f, found := findField(def, w.Field)
				if !found {
					addFinding(SeverityError, "dashboard.unknown_field", dash.ID+"."+w.ID, fmt.Sprintf("references unknown field %q on %q", w.Field, def.ID))
				} else if (w.Metric == "sum" || w.Metric == "avg") && f.Kind != "number" {
					addFinding(SeverityError, "dashboard.non_numeric_metric", dash.ID+"."+w.ID, fmt.Sprintf("metric %q requires a number field, got %q (%s)", w.Metric, f.ID, f.Kind))
				}
			}
			if w.GroupBy != "" {
				if _, found := findField(def, w.GroupBy); !found {
					addFinding(SeverityError, "dashboard.unknown_field", dash.ID+"."+w.ID+".group_by", fmt.Sprintf("references unknown field %q on %q", w.GroupBy, def.ID))
				}
			}
			if w.DateField != "" && w.DateField != "created_at" && w.DateField != "updated_at" {
				if _, found := findField(def, w.DateField); !found {
					addFinding(SeverityError, "dashboard.unknown_field", dash.ID+"."+w.ID+".date_field", fmt.Sprintf("references unknown field %q on %q", w.DateField, def.ID))
				}
			}
			for fk := range w.Filters {
				if _, found := findField(def, fk); !found && (def.States == nil || def.States.Field != fk) && fk != "status" {
					addFinding(SeverityError, "dashboard.unknown_field", dash.ID+"."+w.ID+".filters."+fk, fmt.Sprintf("references unknown filter field %q on %q", fk, def.ID))
				}
			}
		}
	}

	// Security & UX lints across content types.
	for _, def := range defs {
		for _, f := range def.Fields {
			if def.Public && f.PII && !f.Private {
				addFinding(SeverityWarn, "security.public_pii", def.ID+"."+f.ID, "public content type exposes a PII field without private: true")
			}
		}
		for _, act := range def.Actions {
			if act.Style == "danger" && (act.Confirm == nil || !act.Confirm.Enabled) && act.ID != "" {
				addFinding(SeverityWarn, "ux.danger_without_confirm", def.ID+".actions."+act.ID, "danger action declares no confirm prompt")
			}
		}
		for _, conv := range def.Conversions {
			if conv.Style == "danger" && (conv.Confirm == nil || !conv.Confirm.Enabled) {
				addFinding(SeverityWarn, "ux.danger_without_confirm", def.ID+".conversions."+conv.ID, "danger conversion declares no confirm prompt")
			}
		}
		if def.States != nil {
			for _, tr := range def.States.Transitions {
				if tr.Style == "danger" && (tr.Confirm == nil || !tr.Confirm.Enabled) {
					addFinding(SeverityWarn, "ux.danger_without_confirm", def.ID+".states."+tr.From+"_to_"+tr.To, "danger state transition declares no confirm prompt")
				}
			}
			checkUnreachableStates(def, addFinding)
		}
	}

	// Optional multi-locale completeness warning when i18n is enabled with >1 locale.
	if cfg.I18N.Enabled && len(cfg.I18N.Locales) > 1 {
		locales := normalizeLocales(cfg.I18N.Locales, cfg.I18N.DefaultLocale)
		for _, def := range defs {
			for _, loc := range locales {
				if !hasLocale(def.Labels, loc) {
					addFinding(SeverityWarn, "i18n.missing_label", def.ID+".labels."+loc, fmt.Sprintf("missing %q translation for content type label %q", loc, def.Label))
				}
			}
		}
	}

	return report, defs, nil
}

// LoadContentTypes loads validated content-type definitions from dir.
func LoadContentTypes(dir string) ([]contenttypes.Definition, error) {
	return contenttypes.LoadDir(dir)
}

func checkUnreachableStates(def contenttypes.Definition, add func(Severity, string, string, string)) {
	sf, ok := findField(def, def.States.Field)
	if !ok {
		return
	}
	adj := map[string][]string{}
	for _, tr := range def.States.Transitions {
		adj[tr.From] = append(adj[tr.From], tr.To)
	}
	visited := map[string]bool{def.States.Initial: true}
	queue := []string{def.States.Initial}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, nxt := range adj[cur] {
			if !visited[nxt] {
				visited[nxt] = true
				queue = append(queue, nxt)
			}
		}
	}
	for _, opt := range sf.Options {
		if !visited[opt] {
			add(SeverityWarn, "states.unreachable", def.ID+"."+def.States.Field+"."+opt, fmt.Sprintf("state %q is not reachable from initial state %q", opt, def.States.Initial))
		}
	}
}

func findField(def contenttypes.Definition, id string) (contenttypes.Field, bool) {
	for _, f := range def.Fields {
		if f.ID == id {
			return f, true
		}
	}
	return contenttypes.Field{}, false
}

func normalizeLocales(locales []string, def string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range append(append([]string(nil), locales...), def) {
		l := strings.ToLower(strings.TrimSpace(raw))
		if l != "" && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	sort.Strings(out)
	return out
}

func hasLocale(m map[string]string, loc string) bool {
	for k, v := range m {
		if strings.EqualFold(strings.TrimSpace(k), loc) && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}
