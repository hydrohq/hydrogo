package printdoc

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/hydrohq/hydrogo/internal/pathguard"
)

//go:embed templates/*.html
var builtinTemplatesFS embed.FS

const (
	// DefaultTemplate is the fallback template name when none is specified.
	DefaultTemplate = "document"
	maxTemplateSize = 1 << 20 // 1 MiB
)

var (
	// ErrInvalidTemplateName is returned when a template name fails strict validation.
	ErrInvalidTemplateName = errors.New("invalid print template name")
	// ErrTemplateNotFound is returned when the requested template is not registered.
	ErrTemplateNotFound = errors.New("print template not found")

	templateNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// ValidateTemplateName ensures a template identifier is a safe, single-segment
// lowercase slug with no path separators, dots, or traversal characters.
func ValidateTemplateName(name string) error {
	if !templateNamePattern.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrInvalidTemplateName, name)
	}
	return nil
}

// TemplateMeta describes a registered print template.
type TemplateMeta struct {
	Name           string  `json:"name"`
	Label          string  `json:"label"`
	DefaultProfile Profile `json:"default_profile"`
	Custom         bool    `json:"custom,omitempty"`
}

// FieldEntry is a single displayable field in a rendered document.
type FieldEntry struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value string `json:"value"`
	Kind  string `json:"kind,omitempty"`
}

// ItemColumn names one column of a line-items table.
type ItemColumn struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// DocumentData is the context passed to html/template print templates.
// All fields are rendered through html/template contextual auto-escaping.
type DocumentData struct {
	Template        string
	Profile         Profile
	Title           string
	Collection      string
	CollectionLabel string
	RecordID        string
	Locale          string
	PrintedAt       string
	Tenant          string
	Fields          []FieldEntry
	Record          map[string]any
	Items           []any
	ItemColumns     []ItemColumn
	ItemRows        [][]string
}

type registeredTemplate struct {
	meta TemplateMeta
	tmpl *template.Template
}

// Engine manages built-in and custom html/template print templates.
type Engine struct {
	mu        sync.RWMutex
	templates map[string]registeredTemplate
}

// Option configures an Engine during construction.
type Option func(*Engine) error

// WithTemplatesDir loads custom *.html templates from dir, rejecting symlinks
// and path traversal attempts. Missing directory is ignored so zero-config
// deployments work without creating an empty folder.
func WithTemplatesDir(dir string) Option {
	return func(e *Engine) error {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			return nil
		}
		return e.loadDir(trimmed)
	}
}

// NewEngine creates a print Engine preloaded with built-in templates (invoice,
// quote, receipt, service_slip, document) and applies any options.
func NewEngine(opts ...Option) (*Engine, error) {
	e := &Engine{
		templates: make(map[string]registeredTemplate),
	}
	if err := e.loadBuiltins(); err != nil {
		return nil, err
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(e); err != nil {
			return nil, err
		}
	}
	return e, nil
}

func (e *Engine) loadBuiltins() error {
	builtins := []TemplateMeta{
		{Name: "document", Label: "Document", DefaultProfile: ProfileA4},
		{Name: "invoice", Label: "Invoice", DefaultProfile: ProfileA4},
		{Name: "quote", Label: "Quotation", DefaultProfile: ProfileA4},
		{Name: "receipt", Label: "Receipt (80mm)", DefaultProfile: Profile80mm},
		{Name: "service_slip", Label: "Service Slip (A5)", DefaultProfile: ProfileA5},
	}
	for _, meta := range builtins {
		raw, err := fs.ReadFile(builtinTemplatesFS, "templates/"+meta.Name+".html")
		if err != nil {
			return fmt.Errorf("read built-in print template %q: %w", meta.Name, err)
		}
		if err := e.registerLocked(meta, string(raw)); err != nil {
			return fmt.Errorf("parse built-in print template %q: %w", meta.Name, err)
		}
	}
	return nil
}

// loadDir reads custom *.html templates from dir safely.
func (e *Engine) loadDir(dir string) error {
	if strings.ContainsRune(dir, '\x00') {
		return errors.New("print templates dir contains null byte")
	}
	if err := pathguard.RejectSymlinkComponents(dir); err != nil {
		return fmt.Errorf("print templates dir: %w", err)
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve print templates dir: %w", err)
	}
	info, err := os.Lstat(absRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat print templates dir: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("print templates dir must be a real directory: %s", absRoot)
	}

	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return fmt.Errorf("read print templates dir: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		filename := entry.Name()
		if !strings.HasSuffix(filename, ".html") {
			continue
		}
		stem := strings.TrimSuffix(filename, ".html")
		if err := ValidateTemplateName(stem); err != nil {
			return fmt.Errorf("custom template file %q: %w", filename, err)
		}
		candidate := filepath.Join(absRoot, filename)
		rel, err := filepath.Rel(absRoot, candidate)
		if err != nil || rel != filename || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return fmt.Errorf("custom template path escapes root: %q", filename)
		}
		fileInfo, err := os.Lstat(candidate)
		if err != nil {
			return fmt.Errorf("stat custom template %q: %w", filename, err)
		}
		if fileInfo.Mode()&os.ModeSymlink != 0 || !fileInfo.Mode().IsRegular() {
			return fmt.Errorf("custom template %q must be a regular non-symlink file", filename)
		}
		if fileInfo.Size() > maxTemplateSize {
			return fmt.Errorf("custom template %q exceeds %d bytes", filename, maxTemplateSize)
		}
		raw, err := os.ReadFile(candidate) // #nosec G304 -- validated against absRoot, non-symlink, and allowlist pattern
		if err != nil {
			return fmt.Errorf("read custom template %q: %w", filename, err)
		}
		meta := TemplateMeta{
			Name:           stem,
			Label:          humanizeTemplateName(stem),
			DefaultProfile: ProfileA4,
			Custom:         true,
		}
		if err := e.Register(meta.Name, meta.Label, meta.DefaultProfile, string(raw), true); err != nil {
			return fmt.Errorf("register custom template %q: %w", filename, err)
		}
	}
	return nil
}

// Register compiles and registers a template under name with strict
// html/template contextual auto-escaping.
func (e *Engine) Register(name, label string, defaultProfile Profile, src string, custom bool) error {
	if err := ValidateTemplateName(name); err != nil {
		return err
	}
	profile, err := ParseProfile(string(defaultProfile), ProfileA4)
	if err != nil {
		return err
	}
	if strings.TrimSpace(label) == "" {
		label = humanizeTemplateName(name)
	}
	meta := TemplateMeta{
		Name:           name,
		Label:          label,
		DefaultProfile: profile,
		Custom:         custom,
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.registerLocked(meta, src)
}

func (e *Engine) registerLocked(meta TemplateMeta, src string) error {
	tmpl, err := template.New(meta.Name).Funcs(safeFuncMap()).Parse(src)
	if err != nil {
		return err
	}
	e.templates[meta.Name] = registeredTemplate{
		meta: meta,
		tmpl: tmpl,
	}
	return nil
}

// List returns metadata for all registered templates sorted by name.
func (e *Engine) List() []TemplateMeta {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]TemplateMeta, 0, len(e.templates))
	for _, entry := range e.templates {
		out = append(out, entry.meta)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

// Render executes the named template with strict html/template auto-escaping.
func (e *Engine) Render(ctx context.Context, templateName string, profileOverride Profile, data DocumentData) ([]byte, TemplateMeta, error) {
	if err := ctx.Err(); err != nil {
		return nil, TemplateMeta{}, err
	}
	if err := ValidateTemplateName(templateName); err != nil {
		return nil, TemplateMeta{}, err
	}
	e.mu.RLock()
	entry, ok := e.templates[templateName]
	e.mu.RUnlock()
	if !ok {
		return nil, TemplateMeta{}, fmt.Errorf("%w: %s", ErrTemplateNotFound, templateName)
	}

	profile := entry.meta.DefaultProfile
	if profileOverride != "" {
		parsed, err := ParseProfile(string(profileOverride), entry.meta.DefaultProfile)
		if err != nil {
			return nil, TemplateMeta{}, err
		}
		profile = parsed
	}
	data.Template = entry.meta.Name
	data.Profile = profile

	var buf bytes.Buffer
	if err := entry.tmpl.Execute(&buf, data); err != nil {
		return nil, TemplateMeta{}, fmt.Errorf("execute print template %q: %w", templateName, err)
	}
	return buf.Bytes(), entry.meta, nil
}

// safeFuncMap provides pure formatting helpers without any unsafe HTML/CSS/JS
// bypasses (no template.HTML, template.CSS, template.JS, or template.HTMLAttr).
func safeFuncMap() template.FuncMap {
	return template.FuncMap{
		"add": func(a, b int) int { return a + b },
		"formatVal": func(v any) string {
			return FormatValue(v)
		},
	}
}

// FormatValue converts an arbitrary record field value into a clean string for
// template rendering (html/template will still contextually escape it).
func FormatValue(v any) string {
	if v == nil {
		return "—"
	}
	switch val := v.(type) {
	case string:
		if val == "" {
			return "—"
		}
		return val
	case []string:
		if len(val) == 0 {
			return "—"
		}
		return strings.Join(val, ", ")
	case []any:
		if len(val) == 0 {
			return "—"
		}
		parts := make([]string, 0, len(val))
		for _, item := range val {
			parts = append(parts, FormatValue(item))
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if len(val) == 0 {
			return "—"
		}
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s: %s", k, FormatValue(val[k])))
		}
		return strings.Join(parts, " · ")
	default:
		return fmt.Sprint(val)
	}
}

func humanizeTemplateName(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool {
		return r == '_' || r == '-'
	})
	for i, part := range parts {
		if len(part) == 0 {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}
