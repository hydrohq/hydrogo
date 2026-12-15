// Package workflows provides declarative, crash-recoverable durable workflows
// backed by SQL persistence, retry policies, delays, and tenant isolation.
package workflows

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	MaxStepsPerWorkflow = 32
	MaxRetryAttempts    = 20
	MaxDelayDuration    = 365 * 24 * time.Hour
)

var (
	workflowIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	ErrUnknownAction  = errors.New("unknown workflow step action")
)

// Definition declares one durable multi-step workflow loaded from YAML.
type Definition struct {
	ID          string  `json:"id" yaml:"id"`
	Name        string  `json:"name,omitempty" yaml:"name,omitempty"`
	Description string  `json:"description,omitempty" yaml:"description,omitempty"`
	Enabled     *bool   `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	Trigger     Trigger `json:"trigger" yaml:"trigger"`
	Steps       []Step  `json:"steps" yaml:"steps"`
}

// IsEnabled reports whether the workflow is active (defaults to true).
func (d Definition) IsEnabled() bool {
	return d.Enabled == nil || *d.Enabled
}

// Trigger defines how a workflow run starts.
type Trigger struct {
	Event  string `json:"event,omitempty" yaml:"event,omitempty"`
	Cron   string `json:"cron,omitempty" yaml:"cron,omitempty"`
	Manual bool   `json:"manual,omitempty" yaml:"manual,omitempty"`
}

// RetryPolicy bounds automatic retries of a single workflow step.
type RetryPolicy struct {
	MaxAttempts int    `json:"max_attempts,omitempty" yaml:"max_attempts,omitempty"`
	Backoff     string `json:"backoff,omitempty" yaml:"backoff,omitempty"`
}

// StepUI stores optional visual canvas coordinates for a workflow node.
type StepUI struct {
	X float64 `json:"x" yaml:"x"`
	Y float64 `json:"y" yaml:"y"`
}

// Step defines one action or branching node inside a workflow.
type Step struct {
	ID                     string            `json:"id" yaml:"id"`
	Label                  string            `json:"label,omitempty" yaml:"label,omitempty"`
	Action                 string            `json:"action" yaml:"action"`
	When                   string            `json:"when,omitempty" yaml:"when,omitempty"`
	Next                   string            `json:"next,omitempty" yaml:"next,omitempty"`
	OnTrue                 string            `json:"on_true,omitempty" yaml:"on_true,omitempty"`
	OnFalse                string            `json:"on_false,omitempty" yaml:"on_false,omitempty"`
	UI                     *StepUI           `json:"ui,omitempty" yaml:"ui,omitempty"`
	Duration               string            `json:"duration,omitempty" yaml:"duration,omitempty"`
	URL                    string            `json:"url,omitempty" yaml:"url,omitempty"`
	Method                 string            `json:"method,omitempty" yaml:"method,omitempty"`
	Headers                map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	Body                   map[string]any    `json:"body,omitempty" yaml:"body,omitempty"`
	AllowInternal          bool              `json:"allow_internal,omitempty" yaml:"allow_internal,omitempty"`
	To                     string            `json:"to,omitempty" yaml:"to,omitempty"`
	Subject                string            `json:"subject,omitempty" yaml:"subject,omitempty"`
	Text                   string            `json:"text,omitempty" yaml:"text,omitempty"`
	Collection             string            `json:"collection,omitempty" yaml:"collection,omitempty"`
	RecordID               string            `json:"record_id,omitempty" yaml:"record_id,omitempty"`
	Data                   map[string]any    `json:"data,omitempty" yaml:"data,omitempty"`
	Handler                string            `json:"handler,omitempty" yaml:"handler,omitempty"`
	Input                  map[string]any    `json:"input,omitempty" yaml:"input,omitempty"`
	ApproverRoles          []string          `json:"approver_roles,omitempty" yaml:"approver_roles,omitempty"`
	ApproverPermissions    []string          `json:"approver_permissions,omitempty" yaml:"approver_permissions,omitempty"`
	ApproverUsers          []string          `json:"approver_users,omitempty" yaml:"approver_users,omitempty"`
	MinApprovals           int               `json:"min_approvals,omitempty" yaml:"min_approvals,omitempty"`
	Timeout                string            `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	OnTimeout              string            `json:"on_timeout,omitempty" yaml:"on_timeout,omitempty"`
	EscalateRoles          []string          `json:"escalate_roles,omitempty" yaml:"escalate_roles,omitempty"`
	TitleTemplate          string            `json:"title_template,omitempty" yaml:"title_template,omitempty"`
	SummaryFields          []string          `json:"summary_fields,omitempty" yaml:"summary_fields,omitempty"`
	RequireCommentOnReject *bool             `json:"require_comment_on_reject,omitempty" yaml:"require_comment_on_reject,omitempty"`
	Retry                  RetryPolicy       `json:"retry,omitempty" yaml:"retry,omitempty"`
}

// ShouldRequireCommentOnReject reports whether rejecting this approval step requires a non-empty comment (defaults to true).
func (s Step) ShouldRequireCommentOnReject() bool {
	return s.RequireCommentOnReject == nil || *s.RequireCommentOnReject
}

// LoadDir reads and validates all *.yaml / *.yml workflow definitions in dir.
// If dir does not exist, it returns nil, nil so workflows stay opt-in.
func LoadDir(dir string) ([]Definition, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read workflows directory %s: %w", dir, err)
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

	defs := make([]Definition, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path) // #nosec G304 -- reads YAML workflow files inside configured directory
		if err != nil {
			return nil, fmt.Errorf("read workflow %s: %w", path, err)
		}
		var def Definition
		dec := yaml.NewDecoder(strings.NewReader(string(raw)))
		dec.KnownFields(true)
		if err := dec.Decode(&def); err != nil {
			return nil, fmt.Errorf("parse workflow %s: %w", path, err)
		}
		def.ID = strings.TrimSpace(def.ID)
		if err := def.Validate(); err != nil {
			return nil, fmt.Errorf("validate workflow %s: %w", path, err)
		}
		if _, dup := seen[def.ID]; dup {
			return nil, fmt.Errorf("duplicate workflow id %q in %s", def.ID, path)
		}
		seen[def.ID] = struct{}{}
		defs = append(defs, def)
	}
	return defs, nil
}

// IsGraph reports whether the definition uses explicit DAG edges or branching nodes.
func (d Definition) IsGraph() bool {
	for _, s := range d.Steps {
		if strings.TrimSpace(s.Next) != "" ||
			strings.TrimSpace(s.OnTrue) != "" ||
			strings.TrimSpace(s.OnFalse) != "" ||
			strings.TrimSpace(s.Action) == "if_else" {
			return true
		}
	}
	return false
}

// Validate checks structural, trigger, graph, and action rules for a Definition.
func (d Definition) Validate() error {
	return ValidateDefinition(d)
}

func UnusedPlaceholder() {}
