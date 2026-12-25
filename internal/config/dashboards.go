package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	MaxDashboards        = 32
	MaxDashboardWidgets  = 24
	MaxDashboardWidgetLB = 200
)

var dashboardSlugRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)

// DashboardConfig declares a schema-driven Admin Studio dashboard rendered on
// top of the exact-decimal Aggregate API.
type DashboardConfig struct {
	ID           string            `yaml:"id" json:"id"`
	Title        string            `yaml:"title" json:"title"`
	Titles       map[string]string `yaml:"titles,omitempty" json:"titles,omitempty"`
	Description  string            `yaml:"description,omitempty" json:"description,omitempty"`
	Descriptions map[string]string `yaml:"descriptions,omitempty" json:"descriptions,omitempty"`
	Icon         string            `yaml:"icon,omitempty" json:"icon,omitempty"`
	Permission   string            `yaml:"permission,omitempty" json:"permission,omitempty"`
	Roles        []string          `yaml:"roles,omitempty" json:"roles,omitempty"`
	DefaultRange string            `yaml:"default_range,omitempty" json:"default_range,omitempty"`
	DateField    string            `yaml:"date_field,omitempty" json:"date_field,omitempty"`
	Widgets      []DashboardWidget `yaml:"widgets" json:"widgets"`
}

// DashboardWidget defines one KPI card, chart, or summary table backed by a
// single collection aggregate query.
type DashboardWidget struct {
	ID         string            `yaml:"id" json:"id"`
	Type       string            `yaml:"type" json:"type"`
	Title      string            `yaml:"title" json:"title"`
	Titles     map[string]string `yaml:"titles,omitempty" json:"titles,omitempty"`
	Span       int               `yaml:"span,omitempty" json:"span,omitempty"`
	Collection string            `yaml:"collection" json:"collection"`
	Metric     string            `yaml:"metric,omitempty" json:"metric,omitempty"`
	Field      string            `yaml:"field,omitempty" json:"field,omitempty"`
	GroupBy    string            `yaml:"group_by,omitempty" json:"group_by,omitempty"`
	DateTrunc  string            `yaml:"date_trunc,omitempty" json:"date_trunc,omitempty"`
	DateField  string            `yaml:"date_field,omitempty" json:"date_field,omitempty"`
	Filters    map[string]string `yaml:"filters,omitempty" json:"filters,omitempty"`
	Format     string            `yaml:"format,omitempty" json:"format,omitempty"`
	Currency   string            `yaml:"currency,omitempty" json:"currency,omitempty"`
	Decimals   *int              `yaml:"decimals,omitempty" json:"decimals,omitempty"`
	Permission string            `yaml:"permission,omitempty" json:"permission,omitempty"`
	Roles      []string          `yaml:"roles,omitempty" json:"roles,omitempty"`
	Limit      int               `yaml:"limit,omitempty" json:"limit,omitempty"`
}

// LoadDashboardsDir reads and validates optional dashboards/*.yaml definitions.
// Missing directories return nil, nil so dashboards remain opt-in.
func LoadDashboardsDir(dir string) ([]DashboardConfig, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(trimmed)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read dashboards directory %s: %w", trimmed, err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext == ".yaml" || ext == ".yml" {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	out := make([]DashboardConfig, 0, len(names))
	for _, name := range names {
		full := filepath.Join(trimmed, name)
		raw, err := os.ReadFile(full) // #nosec G304 -- reads YAML dashboard definitions inside configured dashboards_dir
		if err != nil {
			return nil, fmt.Errorf("read dashboard %s: %w", full, err)
		}
		var d DashboardConfig
		dec := yaml.NewDecoder(strings.NewReader(string(raw)))
		dec.KnownFields(true)
		if err := dec.Decode(&d); err != nil {
			return nil, fmt.Errorf("parse dashboard %s: %w", full, err)
		}
		d = normalizeDashboard(d)
		if err := ValidateDashboard(d); err != nil {
			return nil, fmt.Errorf("validate dashboard %s: %w", full, err)
		}
		out = append(out, d)
	}
	if err := ValidateDashboards(out); err != nil {
		return nil, err
	}
	return out, nil
}

// NormalizeDashboard fills defaults (span, metric, default_range, date_field).
func NormalizeDashboard(d DashboardConfig) DashboardConfig {
	return normalizeDashboard(d)
}

func trimLocaleMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		tk := strings.ToLower(strings.TrimSpace(k))
		tv := strings.TrimSpace(v)
		if tk != "" && tv != "" {
			out[tk] = tv
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeDashboard(d DashboardConfig) DashboardConfig {
	d.ID = strings.TrimSpace(d.ID)
	d.Title = strings.TrimSpace(d.Title)
	d.Titles = trimLocaleMap(d.Titles)
	d.Description = strings.TrimSpace(d.Description)
	d.Descriptions = trimLocaleMap(d.Descriptions)
	d.Icon = strings.TrimSpace(d.Icon)
	d.Permission = strings.TrimSpace(d.Permission)
	d.DefaultRange = strings.ToLower(strings.TrimSpace(d.DefaultRange))
	if d.DefaultRange == "" {
		d.DefaultRange = "30d"
	}
	d.DateField = strings.TrimSpace(d.DateField)
	if d.DateField == "" {
		d.DateField = "created_at"
	}
	if len(d.Widgets) > 0 {
		widgets := make([]DashboardWidget, len(d.Widgets))
		for i, w := range d.Widgets {
			w.ID = strings.TrimSpace(w.ID)
			w.Type = strings.ToLower(strings.TrimSpace(w.Type))
			w.Title = strings.TrimSpace(w.Title)
			w.Titles = trimLocaleMap(w.Titles)
			w.Collection = strings.TrimSpace(w.Collection)
			w.Metric = strings.ToLower(strings.TrimSpace(w.Metric))
			if w.Metric == "" {
				w.Metric = "count"
			}
			w.Field = strings.TrimSpace(w.Field)
			w.GroupBy = strings.TrimSpace(w.GroupBy)
			w.DateTrunc = strings.ToLower(strings.TrimSpace(w.DateTrunc))
			w.DateField = strings.TrimSpace(w.DateField)
			w.Format = strings.ToLower(strings.TrimSpace(w.Format))
			if w.Format == "" {
				w.Format = "number"
			}
			w.Currency = strings.ToUpper(strings.TrimSpace(w.Currency))
			w.Permission = strings.TrimSpace(w.Permission)
			if w.Span == 0 {
				if w.Type == "kpi" {
					w.Span = 1
				} else {
					w.Span = 2
				}
			}
			widgets[i] = w
		}
		d.Widgets = widgets
	}
	return d
}

// ValidateDashboards validates uniqueness and bounds across a list of dashboards.
func ValidateDashboards(dashboards []DashboardConfig) error {
	if len(dashboards) > MaxDashboards {
		return fmt.Errorf("at most %d dashboards are allowed", MaxDashboards)
	}
	seen := make(map[string]struct{}, len(dashboards))
	for _, d := range dashboards {
		norm := normalizeDashboard(d)
		if err := ValidateDashboard(norm); err != nil {
			return err
		}
		key := strings.ToLower(norm.ID)
		if _, dup := seen[key]; dup {
			return fmt.Errorf("duplicate dashboard id %q", norm.ID)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// ValidateDashboard checks structural and safety invariants for one DashboardConfig.
func ValidateDashboard(raw DashboardConfig) error {
	d := normalizeDashboard(raw)
	if !dashboardSlugRe.MatchString(d.ID) {
		return fmt.Errorf("invalid dashboard id %q", raw.ID)
	}
	if d.Title == "" || hasControlChars(d.Title) {
		return fmt.Errorf("dashboard %q title is required", d.ID)
	}
	if hasControlChars(d.Permission) || hasControlChars(d.DateField) {
		return fmt.Errorf("dashboard %q contains invalid control characters", d.ID)
	}
	switch d.DefaultRange {
	case "7d", "30d", "90d", "365d", "all":
	default:
		return fmt.Errorf("dashboard %q unsupported default_range %q", d.ID, raw.DefaultRange)
	}
	if len(d.Widgets) == 0 || len(d.Widgets) > MaxDashboardWidgets {
		return fmt.Errorf("dashboard %q must define 1-%d widgets", d.ID, MaxDashboardWidgets)
	}
	seenW := make(map[string]struct{}, len(d.Widgets))
	for i, w := range d.Widgets {
		if !dashboardSlugRe.MatchString(w.ID) {
			return fmt.Errorf("dashboard %q widget[%d] invalid id %q", d.ID, i, w.ID)
		}
		if _, dup := seenW[w.ID]; dup {
			return fmt.Errorf("dashboard %q duplicate widget id %q", d.ID, w.ID)
		}
		seenW[w.ID] = struct{}{}
		if err := validateDashboardWidget(d.ID, w); err != nil {
			return err
		}
	}
	return nil
}

func validateDashboardWidget(dashID string, w DashboardWidget) error {
	if w.Title == "" || hasControlChars(w.Title) {
		return fmt.Errorf("dashboard %q widget %q title is required", dashID, w.ID)
	}
	switch w.Type {
	case "kpi", "bar", "line", "donut", "table":
	default:
		return fmt.Errorf("dashboard %q widget %q unsupported type %q", dashID, w.ID, w.Type)
	}
	if w.Span < 1 || w.Span > 4 {
		return fmt.Errorf("dashboard %q widget %q span must be 1..4", dashID, w.ID)
	}
	if !dashboardSlugRe.MatchString(w.Collection) {
		return fmt.Errorf("dashboard %q widget %q invalid collection %q", dashID, w.ID, w.Collection)
	}
	switch w.Metric {
	case "count", "sum", "avg", "min", "max":
	default:
		return fmt.Errorf("dashboard %q widget %q unsupported metric %q", dashID, w.ID, w.Metric)
	}
	if w.Metric != "count" && w.Field == "" {
		return fmt.Errorf("dashboard %q widget %q metric %q requires field", dashID, w.ID, w.Metric)
	}
	if w.Field != "" && hasControlChars(w.Field) {
		return fmt.Errorf("dashboard %q widget %q field contains invalid characters", dashID, w.ID)
	}
	if w.GroupBy != "" && hasControlChars(w.GroupBy) {
		return fmt.Errorf("dashboard %q widget %q group_by contains invalid characters", dashID, w.ID)
	}
	switch w.DateTrunc {
	case "", "day", "week", "month", "year":
	default:
		return fmt.Errorf("dashboard %q widget %q unsupported date_trunc %q", dashID, w.ID, w.DateTrunc)
	}
	if w.DateTrunc != "" && w.GroupBy == "" {
		return fmt.Errorf("dashboard %q widget %q date_trunc requires group_by", dashID, w.ID)
	}
	switch w.Format {
	case "number", "currency", "percent":
	default:
		return fmt.Errorf("dashboard %q widget %q unsupported format %q", dashID, w.ID, w.Format)
	}
	if w.Decimals != nil && (*w.Decimals < 0 || *w.Decimals > 8) {
		return fmt.Errorf("dashboard %q widget %q decimals must be 0..8", dashID, w.ID)
	}
	if w.Limit < 0 || w.Limit > MaxDashboardWidgetLB {
		return fmt.Errorf("dashboard %q widget %q limit must be 0..%d", dashID, w.ID, MaxDashboardWidgetLB)
	}
	if len(w.Filters) > 16 {
		return fmt.Errorf("dashboard %q widget %q allows at most 16 filters", dashID, w.ID)
	}
	for fk, fv := range w.Filters {
		if strings.TrimSpace(fk) == "" || hasControlChars(fk) || hasControlChars(fv) {
			return fmt.Errorf("dashboard %q widget %q invalid filter %q", dashID, w.ID, fk)
		}
	}
	return nil
}

var _ = errors.New
