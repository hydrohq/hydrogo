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

	"github.com/hydrohq/hydrogo/internal/cron"
	"github.com/hydrohq/hydrogo/internal/eventcatalog"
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

// Step defines one sequential action inside a workflow.
type Step struct {
	ID                     string            `json:"id" yaml:"id"`
	Action                 string            `json:"action" yaml:"action"`
	When                   string            `json:"when,omitempty" yaml:"when,omitempty"`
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

// Validate checks structural, trigger, and action rules for a Definition.
func (d Definition) Validate() error {
	id := strings.TrimSpace(d.ID)
	if !workflowIDPattern.MatchString(id) {
		return fmt.Errorf("invalid workflow id %q", d.ID)
	}
	event := strings.TrimSpace(d.Trigger.Event)
	cronExpr := strings.TrimSpace(d.Trigger.Cron)
	if event == "" && cronExpr == "" && !d.Trigger.Manual {
		return errors.New("trigger requires at least one of event, cron, or manual")
	}
	if event != "" {
		if known, _ := eventcatalog.TopicPolicy(event); !known {
			return fmt.Errorf("unknown trigger event %q", event)
		}
	}
	if cronExpr != "" {
		if _, err := cron.Parse(cronExpr); err != nil {
			return fmt.Errorf("invalid trigger cron %q: %w", cronExpr, err)
		}
	}
	if len(d.Steps) == 0 || len(d.Steps) > MaxStepsPerWorkflow {
		return fmt.Errorf("workflow must define 1-%d steps", MaxStepsPerWorkflow)
	}
	stepIDs := make(map[string]struct{}, len(d.Steps))
	for i, step := range d.Steps {
		sid := strings.TrimSpace(step.ID)
		if !workflowIDPattern.MatchString(sid) {
			return fmt.Errorf("step %d has invalid id %q", i, step.ID)
		}
		if _, dup := stepIDs[sid]; dup {
			return fmt.Errorf("duplicate step id %q", sid)
		}
		stepIDs[sid] = struct{}{}
		if err := validateStep(step); err != nil {
			return fmt.Errorf("step %q: %w", sid, err)
		}
	}
	return nil
}

func validateStep(s Step) error {
	if strings.TrimSpace(s.When) != "" {
		if err := ValidateCondition(s.When); err != nil {
			return fmt.Errorf("invalid when condition: %w", err)
		}
	}
	if s.Retry.MaxAttempts < 0 || s.Retry.MaxAttempts > MaxRetryAttempts {
		return fmt.Errorf("retry.max_attempts must be 0..%d", MaxRetryAttempts)
	}
	if strings.TrimSpace(s.Retry.Backoff) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(s.Retry.Backoff))
		if err != nil || d <= 0 {
			return fmt.Errorf("invalid retry.backoff %q", s.Retry.Backoff)
		}
	}
	switch strings.TrimSpace(s.Action) {
	case "delay":
		dur, err := time.ParseDuration(strings.TrimSpace(s.Duration))
		if err != nil || dur <= 0 || dur > MaxDelayDuration {
			return fmt.Errorf("delay requires positive duration <= %s", MaxDelayDuration)
		}
	case "http.request", "http.post", "http.get":
		if strings.TrimSpace(s.URL) == "" {
			return errors.New("url is required")
		}
		if s.Method != "" {
			switch strings.ToUpper(strings.TrimSpace(s.Method)) {
			case "GET", "POST", "PUT", "PATCH", "DELETE":
			default:
				return fmt.Errorf("unsupported HTTP method %q", s.Method)
			}
		}
	case "mail.send":
		if strings.TrimSpace(s.To) == "" || strings.TrimSpace(s.Subject) == "" {
			return errors.New("to and subject are required")
		}
	case "record.create":
		if strings.TrimSpace(s.Collection) == "" {
			return errors.New("collection is required")
		}
	case "record.update":
		if strings.TrimSpace(s.Collection) == "" || strings.TrimSpace(s.RecordID) == "" {
			return errors.New("collection and record_id are required")
		}
	case "go.handler":
		if strings.TrimSpace(s.Handler) == "" {
			return errors.New("handler name is required")
		}
	case "approval":
		if len(cloneStrings(s.ApproverRoles)) == 0 && len(cloneStrings(s.ApproverPermissions)) == 0 && len(cloneStrings(s.ApproverUsers)) == 0 {
			return errors.New("approval step requires at least one of approver_roles, approver_permissions, or approver_users")
		}
		if s.MinApprovals < 0 || s.MinApprovals > 100 {
			return errors.New("min_approvals must be between 0 and 100")
		}
		if strings.TrimSpace(s.Timeout) != "" {
			dur, err := time.ParseDuration(strings.TrimSpace(s.Timeout))
			if err != nil || dur <= 0 || dur > MaxDelayDuration {
				return fmt.Errorf("approval timeout requires positive duration <= %s", MaxDelayDuration)
			}
		}
		onTimeout := strings.ToLower(strings.TrimSpace(s.OnTimeout))
		switch onTimeout {
		case "", "reject":
		case "escalate":
			if strings.TrimSpace(s.Timeout) == "" {
				return errors.New("on_timeout=escalate requires timeout")
			}
			if len(cloneStrings(s.EscalateRoles)) == 0 {
				return errors.New("on_timeout=escalate requires escalate_roles")
			}
		default:
			return fmt.Errorf("unsupported on_timeout %q (expected reject or escalate)", s.OnTimeout)
		}
	default:
		return fmt.Errorf("%w: %q", ErrUnknownAction, s.Action)
	}
	return nil
}
