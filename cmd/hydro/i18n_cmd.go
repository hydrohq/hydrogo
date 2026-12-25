package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"gopkg.in/yaml.v3"
)

type i18nConfigFile struct {
	ContentTypesDir string          `yaml:"content_types_dir"`
	DashboardsDir   string          `yaml:"dashboards_dir"`
	I18N            config.I18N     `yaml:"i18n"`
	AdminApp        config.AdminApp `yaml:"admin_app"`
}

type i18nMissingItem struct {
	Locale string `json:"locale"`
	Path   string `json:"path"`
	Source string `json:"source"`
}

type i18nLocaleReport struct {
	Locale     string   `json:"locale"`
	Total      int      `json:"total"`
	Translated int      `json:"translated"`
	Missing    int      `json:"missing"`
	Keys       []string `json:"keys,omitempty"`
}

type i18nCheckReport struct {
	Locales []string           `json:"locales"`
	Total   int                `json:"total"`
	ByLoc   []i18nLocaleReport `json:"by_locale"`
	Missing []i18nMissingItem  `json:"missing,omitempty"`
}

func i18nCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(stdout, "Usage: hydro i18n check [--config config.yaml] [--json] [--strict]")
		return nil
	}
	if args[0] != "check" {
		return fmt.Errorf("unknown i18n subcommand %q (expected check)", args[0])
	}
	return runI18nCheck(args[1:], stdout, stderr)
}

func runI18nCheck(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("i18n check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "path to config.yaml")
	asJSON := fs.Bool("json", false, "output JSON report")
	strict := fs.Bool("strict", false, "exit non-zero if any translation is missing")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var cfg i18nConfigFile
	cfgFile := strings.TrimSpace(*configPath)
	if cfgFile == "" {
		if _, err := os.Stat("config.yaml"); err == nil {
			cfgFile = "config.yaml"
		}
	}
	if cfgFile != "" {
		raw, err := os.ReadFile(cfgFile) // #nosec G304 -- user-provided --config path for local CLI audit
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return fmt.Errorf("parse config %s: %w", cfgFile, err)
		}
	}

	resolveDir := func(configured, fallback string) string {
		dir := strings.TrimSpace(configured)
		if dir == "" {
			dir = fallback
		}
		if !filepath.IsAbs(dir) && cfgFile != "" {
			candidate := filepath.Join(filepath.Dir(cfgFile), dir)
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				return candidate
			}
		}
		return dir
	}

	locales := normalizeCheckLocales(cfg.I18N.Locales, cfg.I18N.DefaultLocale)
	ctDir := resolveDir(cfg.ContentTypesDir, "content-types")
	dashDir := resolveDir(cfg.DashboardsDir, "dashboards")

	var defs []contenttypes.Definition
	if info, err := os.Stat(ctDir); err == nil && info.IsDir() {
		loaded, err := contenttypes.LoadDir(ctDir)
		if err != nil {
			return err
		}
		defs = loaded
	}

	fromDir, err := config.LoadDashboardsDir(dashDir)
	if err != nil {
		return err
	}
	dashboards := make([]config.DashboardConfig, 0, len(cfg.AdminApp.Dashboards)+len(fromDir))
	for _, d := range cfg.AdminApp.Dashboards {
		dashboards = append(dashboards, config.NormalizeDashboard(d))
	}
	dashboards = append(dashboards, fromDir...)

	report := auditI18n(locales, defs, dashboards, cfg.AdminApp)

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(stdout, "i18n check (%d checkable keys across %s)\n", report.Total, strings.Join(report.Locales, ", "))
		for _, lr := range report.ByLoc {
			fmt.Fprintf(stdout, "  %-6s  %d/%d translated  (%d missing)\n", lr.Locale, lr.Translated, lr.Total, lr.Missing)
		}
		for _, m := range report.Missing {
			fmt.Fprintf(stdout, "  missing [%s] %s (%s)\n", m.Locale, m.Path, m.Source)
		}
	}

	if *strict && len(report.Missing) > 0 {
		return errors.New("missing translations found")
	}
	return nil
}

func normalizeCheckLocales(locales []string, defaultLocale string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(raw string) {
		loc := strings.ToLower(strings.TrimSpace(raw))
		if loc == "" || seen[loc] {
			return
		}
		seen[loc] = true
		out = append(out, loc)
	}
	for _, l := range locales {
		add(l)
	}
	add(defaultLocale)
	if len(out) == 0 {
		out = []string{"en"}
	}
	sort.Strings(out)
	return out
}

func auditI18n(locales []string, defs []contenttypes.Definition, dashboards []config.DashboardConfig, app config.AdminApp) i18nCheckReport {
	type checkEntry struct {
		path   string
		source string
		values map[string]string
	}
	var entries []checkEntry
	add := func(path, source string, m map[string]string) {
		entries = append(entries, checkEntry{path: path, source: source, values: m})
	}

	addConfirm := func(path string, c *collections.ConfirmPrompt) {
		if c == nil {
			return
		}
		if strings.TrimSpace(c.Title) != "" {
			add(path+".confirm.title", c.Title, c.Titles)
		}
		if strings.TrimSpace(c.Message) != "" {
			add(path+".confirm.message", c.Message, c.Messages)
		}
		if strings.TrimSpace(c.Button) != "" {
			add(path+".confirm.button", c.Button, c.Buttons)
		}
	}

	for _, def := range defs {
		prefix := "content_types." + def.ID
		add(prefix+".label", def.Label, def.Labels)
		if strings.TrimSpace(def.Description) != "" {
			add(prefix+".description", def.Description, def.Descriptions)
		}
		for _, f := range def.Fields {
			fp := prefix + ".fields." + f.ID
			add(fp+".label", f.Label, f.Labels)
			if strings.TrimSpace(f.Help) != "" {
				add(fp+".help", f.Help, f.Helps)
			}
			if strings.TrimSpace(f.Placeholder) != "" {
				add(fp+".placeholder", f.Placeholder, f.Placeholders)
			}
			if f.Kind == "select" {
				for _, opt := range f.Options {
					var optMap map[string]string
					if f.OptionLabels != nil {
						optMap = f.OptionLabels[opt]
					}
					add(fp+".options."+opt, opt, optMap)
				}
			}
		}
		if def.Views != nil {
			for _, tab := range def.Views.Tabs {
				add(prefix+".views.tabs."+tab.ID, tab.Label, tab.Labels)
			}
			if def.Views.Kanban != nil {
				add(prefix+".views.kanban."+def.Views.Kanban.ID, def.Views.Kanban.Label, def.Views.Kanban.Labels)
			}
			if def.Views.Calendar != nil && strings.TrimSpace(def.Views.Calendar.Label) != "" {
				add(prefix+".views.calendar", def.Views.Calendar.Label, def.Views.Calendar.Labels)
			}
		}
		for ai, act := range def.Actions {
			ap := prefix + ".actions." + fallbackID(act.ID, ai)
			if strings.TrimSpace(act.ID) != "" {
				add(ap+".label", act.Label, act.Labels)
			} else if len(act.Labels) > 0 {
				add(ap+".label", act.Label, act.Labels)
			}
			addConfirm(ap, act.Confirm)
		}
		if def.States != nil {
			for _, st := range def.States.Transitions {
				tp := prefix + ".states.transitions." + st.From + "_to_" + st.To
				if strings.TrimSpace(st.Label) != "" {
					add(tp+".label", st.Label, st.Labels)
				}
				addConfirm(tp, st.Confirm)
			}
		}
		for _, conv := range def.Conversions {
			cp := prefix + ".conversions." + conv.ID
			add(cp, conv.Label, conv.Labels)
			addConfirm(cp, conv.Confirm)
		}
	}

	for _, d := range dashboards {
		dp := "dashboards." + d.ID
		add(dp+".title", d.Title, d.Titles)
		if strings.TrimSpace(d.Description) != "" {
			add(dp+".description", d.Description, d.Descriptions)
		}
		for _, w := range d.Widgets {
			add(dp+".widgets."+w.ID+".title", w.Title, w.Titles)
		}
	}

	for _, ws := range app.Workspaces {
		wp := "admin_app.workspaces." + ws.ID
		add(wp+".label", ws.Label, ws.Labels)
		for gi, grp := range ws.SidebarConfig.Groups {
			gp := fmt.Sprintf("%s.groups.%s", wp, fallbackID(grp.ID, gi))
			add(gp+".label", grp.Label, grp.Labels)
			for ii, it := range grp.Items {
				add(fmt.Sprintf("%s.items.%s.label", gp, fallbackID(it.ID, ii)), it.Label, it.Labels)
			}
		}
	}
	for gi, grp := range app.SidebarConfig.Groups {
		gp := fmt.Sprintf("admin_app.sidebar_config.groups.%s", fallbackID(grp.ID, gi))
		add(gp+".label", grp.Label, grp.Labels)
		for ii, it := range grp.Items {
			add(fmt.Sprintf("%s.items.%s.label", gp, fallbackID(it.ID, ii)), it.Label, it.Labels)
		}
	}

	byLoc := make([]i18nLocaleReport, 0, len(locales))
	var missing []i18nMissingItem
	for _, loc := range locales {
		lr := i18nLocaleReport{Locale: loc, Total: len(entries)}
		for _, e := range entries {
			if hasLocaleValue(e.values, loc) {
				lr.Translated++
			} else {
				lr.Missing++
				lr.Keys = append(lr.Keys, e.path)
				missing = append(missing, i18nMissingItem{Locale: loc, Path: e.path, Source: e.source})
			}
		}
		byLoc = append(byLoc, lr)
	}

	return i18nCheckReport{
		Locales: locales,
		Total:   len(entries),
		ByLoc:   byLoc,
		Missing: missing,
	}
}

func hasLocaleValue(m map[string]string, loc string) bool {
	if len(m) == 0 {
		return false
	}
	for k, v := range m {
		if strings.EqualFold(strings.TrimSpace(k), loc) && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

func fallbackID(id string, idx int) string {
	if trimmed := strings.TrimSpace(id); trimmed != "" {
		return trimmed
	}
	return fmt.Sprintf("%d", idx)
}
