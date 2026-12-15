package workflows

import (
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/cron"
	"github.com/hydrohq/hydrogo/internal/eventcatalog"
	"gopkg.in/yaml.v3"
)

// TerminalEdge explicitly ends a branch when placed in Step.Next, OnTrue, or OnFalse.
const TerminalEdge = "__end__"

// ValidationIssue describes a single fixable configuration or graph error on a workflow definition.
type ValidationIssue struct {
	StepID  string `json:"step_id,omitempty"`
	Field   string `json:"field,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ValidationError collects structured ValidationIssues returned by ValidateDefinition or Publish.
type ValidationError struct {
	Issues []ValidationIssue
}

func (e *ValidationError) Error() string {
	if e == nil || len(e.Issues) == 0 {
		return "workflow validation failed"
	}
	first := e.Issues[0]
	if first.StepID != "" {
		return fmt.Sprintf("step %q: %s", first.StepID, first.Message)
	}
	return first.Message
}

// ValidateDefinition validates def as an executable DAG and returns nil or *ValidationError.
func ValidateDefinition(def Definition) error {
	issues := ValidateGraph(def)
	if len(issues) == 0 {
		return nil
	}
	for _, issue := range issues {
		if issue.Code == "unknown_action" {
			return fmt.Errorf("%w: %s", ErrUnknownAction, issue.Message)
		}
	}
	return &ValidationError{Issues: issues}
}

// ValidateDraft enforces minimal structural invariants so unfinished drafts can be saved safely.
func ValidateDraft(def Definition) error {
	id := strings.TrimSpace(def.ID)
	if !workflowIDPattern.MatchString(id) {
		return fmt.Errorf("invalid workflow id %q", def.ID)
	}
	if len(def.Steps) > MaxStepsPerWorkflow {
		return fmt.Errorf("workflow must define at most %d steps", MaxStepsPerWorkflow)
	}
	seen := make(map[string]struct{}, len(def.Steps))
	for i, step := range def.Steps {
		sid := strings.TrimSpace(step.ID)
		if sid == "" {
			return fmt.Errorf("step %d requires a non-empty id", i)
		}
		if !workflowIDPattern.MatchString(sid) {
			return fmt.Errorf("step %d has invalid id %q", i, step.ID)
		}
		if _, dup := seen[sid]; dup {
			return fmt.Errorf("duplicate step id %q", sid)
		}
		seen[sid] = struct{}{}
	}
	return nil
}

// ValidateGraph performs full trigger, step field, edge target, and acyclic DAG checks,
// returning structured per-node ValidationIssues for UI indicators and publish gates.
func ValidateGraph(def Definition) []ValidationIssue {
	var issues []ValidationIssue
	id := strings.TrimSpace(def.ID)
	if !workflowIDPattern.MatchString(id) {
		issues = append(issues, ValidationIssue{
			Field:   "id",
			Code:    "invalid_id",
			Message: fmt.Sprintf("invalid workflow id %q", def.ID),
		})
	}

	event := strings.TrimSpace(def.Trigger.Event)
	cronExpr := strings.TrimSpace(def.Trigger.Cron)
	if event == "" && cronExpr == "" && !def.Trigger.Manual {
		issues = append(issues, ValidationIssue{
			Field:   "trigger",
			Code:    "required",
			Message: "trigger requires at least one of event, cron, or manual",
		})
	}
	if event != "" {
		if known, _ := eventcatalog.TopicPolicy(event); !known {
			issues = append(issues, ValidationIssue{
				Field:   "trigger.event",
				Code:    "unknown_event",
				Message: fmt.Sprintf("unknown trigger event %q", event),
			})
		}
	}
	if cronExpr != "" {
		if _, err := cron.Parse(cronExpr); err != nil {
			issues = append(issues, ValidationIssue{
				Field:   "trigger.cron",
				Code:    "invalid_cron",
				Message: fmt.Sprintf("invalid trigger cron %q: %v", cronExpr, err),
			})
		}
	}

	if len(def.Steps) == 0 || len(def.Steps) > MaxStepsPerWorkflow {
		issues = append(issues, ValidationIssue{
			Field:   "steps",
			Code:    "step_count",
			Message: fmt.Sprintf("workflow must define 1-%d steps", MaxStepsPerWorkflow),
		})
		return issues
	}

	stepIndex := make(map[string]int, len(def.Steps))
	for i, step := range def.Steps {
		sid := strings.TrimSpace(step.ID)
		if !workflowIDPattern.MatchString(sid) {
			issues = append(issues, ValidationIssue{
				StepID:  step.ID,
				Field:   "id",
				Code:    "invalid_step_id",
				Message: fmt.Sprintf("step %d has invalid id %q", i, step.ID),
			})
			continue
		}
		if _, dup := stepIndex[sid]; dup {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "id",
				Code:    "duplicate_step_id",
				Message: fmt.Sprintf("duplicate step id %q", sid),
			})
			continue
		}
		stepIndex[sid] = i
	}

	for _, step := range def.Steps {
		issues = append(issues, validateStepIssues(step)...)
		issues = append(issues, validateStepEdges(step, stepIndex)...)
	}

	if cycleStep, cycleField := detectGraphCycle(def, stepIndex); cycleStep != "" {
		issues = append(issues, ValidationIssue{
			StepID:  cycleStep,
			Field:   cycleField,
			Code:    "cycle",
			Message: "workflow graph contains a cycle",
		})
	}

	return issues
}

func validateStepIssues(s Step) []ValidationIssue {
	var issues []ValidationIssue
	sid := strings.TrimSpace(s.ID)
	action := strings.TrimSpace(s.Action)

	if strings.TrimSpace(s.When) != "" {
		if err := ValidateCondition(s.When); err != nil {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "when",
				Code:    "invalid_condition",
				Message: fmt.Sprintf("invalid condition: %v", err),
			})
		}
	}
	if s.Retry.MaxAttempts < 0 || s.Retry.MaxAttempts > MaxRetryAttempts {
		issues = append(issues, ValidationIssue{
			StepID:  sid,
			Field:   "retry.max_attempts",
			Code:    "invalid_retry",
			Message: fmt.Sprintf("retry.max_attempts must be 0..%d", MaxRetryAttempts),
		})
	}
	if strings.TrimSpace(s.Retry.Backoff) != "" {
		if d, err := time.ParseDuration(strings.TrimSpace(s.Retry.Backoff)); err != nil || d <= 0 {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "retry.backoff",
				Code:    "invalid_retry",
				Message: fmt.Sprintf("invalid retry.backoff %q", s.Retry.Backoff),
			})
		}
	}

	switch action {
	case "delay":
		dur, err := time.ParseDuration(strings.TrimSpace(s.Duration))
		if err != nil || dur <= 0 || dur > MaxDelayDuration {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "duration",
				Code:    "invalid_duration",
				Message: fmt.Sprintf("delay requires positive duration <= %s", MaxDelayDuration),
			})
		}
	case "http.request", "http.post", "http.get":
		if strings.TrimSpace(s.URL) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "url",
				Code:    "required",
				Message: "url is required",
			})
		}
		if s.Method != "" {
			switch strings.ToUpper(strings.TrimSpace(s.Method)) {
			case "GET", "POST", "PUT", "PATCH", "DELETE":
			default:
				issues = append(issues, ValidationIssue{
					StepID:  sid,
					Field:   "method",
					Code:    "invalid_method",
					Message: fmt.Sprintf("unsupported HTTP method %q", s.Method),
				})
			}
		}
	case "mail.send":
		if strings.TrimSpace(s.To) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "to",
				Code:    "required",
				Message: "recipient (to) is required",
			})
		}
		if strings.TrimSpace(s.Subject) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "subject",
				Code:    "required",
				Message: "subject is required",
			})
		}
	case "record.create":
		if strings.TrimSpace(s.Collection) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "collection",
				Code:    "required",
				Message: "collection is required",
			})
		}
	case "record.update":
		if strings.TrimSpace(s.Collection) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "collection",
				Code:    "required",
				Message: "collection is required",
			})
		}
		if strings.TrimSpace(s.RecordID) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "record_id",
				Code:    "required",
				Message: "record_id is required",
			})
		}
	case "go.handler":
		if strings.TrimSpace(s.Handler) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "handler",
				Code:    "required",
				Message: "handler name is required",
			})
		}
	case "approval":
		if len(cloneStrings(s.ApproverRoles)) == 0 && len(cloneStrings(s.ApproverPermissions)) == 0 && len(cloneStrings(s.ApproverUsers)) == 0 {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "approver_roles",
				Code:    "required",
				Message: "approval step requires at least one of approver_roles, approver_permissions, or approver_users",
			})
		}
		if s.MinApprovals < 0 || s.MinApprovals > 100 {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "min_approvals",
				Code:    "invalid_range",
				Message: "min_approvals must be between 0 and 100",
			})
		}
		if strings.TrimSpace(s.Timeout) != "" {
			if dur, err := time.ParseDuration(strings.TrimSpace(s.Timeout)); err != nil || dur <= 0 || dur > MaxDelayDuration {
				issues = append(issues, ValidationIssue{
					StepID:  sid,
					Field:   "timeout",
					Code:    "invalid_duration",
					Message: fmt.Sprintf("approval timeout requires positive duration <= %s", MaxDelayDuration),
				})
			}
		}
		onTimeout := strings.ToLower(strings.TrimSpace(s.OnTimeout))
		switch onTimeout {
		case "", "reject":
		case "escalate":
			if strings.TrimSpace(s.Timeout) == "" {
				issues = append(issues, ValidationIssue{
					StepID:  sid,
					Field:   "timeout",
					Code:    "required",
					Message: "on_timeout=escalate requires timeout",
				})
			}
			if len(cloneStrings(s.EscalateRoles)) == 0 {
				issues = append(issues, ValidationIssue{
					StepID:  sid,
					Field:   "escalate_roles",
					Code:    "required",
					Message: "on_timeout=escalate requires escalate_roles",
				})
			}
		default:
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "on_timeout",
				Code:    "invalid_value",
				Message: fmt.Sprintf("unsupported on_timeout %q (expected reject or escalate)", s.OnTimeout),
			})
		}
	case "if_else":
		if strings.TrimSpace(s.When) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "when",
				Code:    "required",
				Message: "if_else requires a condition in when",
			})
		}
		if strings.TrimSpace(s.OnTrue) == "" && strings.TrimSpace(s.OnFalse) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "on_true",
				Code:    "required",
				Message: "if_else requires at least one branch target (on_true or on_false)",
			})
		}
	case "filter":
		if strings.TrimSpace(s.When) == "" {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   "when",
				Code:    "required",
				Message: "filter requires a condition in when",
			})
		}
	default:
		issues = append(issues, ValidationIssue{
			StepID:  sid,
			Field:   "action",
			Code:    "unknown_action",
			Message: fmt.Sprintf("%q", s.Action),
		})
	}
	return issues
}

func validateStepEdges(s Step, stepIndex map[string]int) []ValidationIssue {
	var issues []ValidationIssue
	sid := strings.TrimSpace(s.ID)
	edges := []struct {
		field  string
		target string
	}{
		{"next", s.Next},
		{"on_true", s.OnTrue},
		{"on_false", s.OnFalse},
	}
	for _, edge := range edges {
		t := strings.TrimSpace(edge.target)
		if t == "" || t == TerminalEdge {
			continue
		}
		if t == sid {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   edge.field,
				Code:    "self_loop",
				Message: fmt.Sprintf("%s cannot point back to step %q", edge.field, sid),
			})
			continue
		}
		if _, ok := stepIndex[t]; !ok {
			issues = append(issues, ValidationIssue{
				StepID:  sid,
				Field:   edge.field,
				Code:    "unknown_target",
				Message: fmt.Sprintf("%s targets unknown step %q", edge.field, t),
			})
		}
	}
	return issues
}

func detectGraphCycle(def Definition, stepIndex map[string]int) (string, string) {
	if !def.IsGraph() {
		return "", ""
	}
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make([]int, len(def.Steps))
	var dfs func(int) (string, string)
	dfs = func(idx int) (string, string) {
		state[idx] = visiting
		step := def.Steps[idx]
		type outEdge struct {
			field  string
			target string
		}
		var outs []outEdge
		if strings.TrimSpace(step.Action) == "if_else" {
			outs = []outEdge{
				{"on_true", step.OnTrue},
				{"on_false", step.OnFalse},
			}
		} else {
			outs = []outEdge{
				{"next", step.Next},
			}
		}
		for _, out := range outs {
			t := strings.TrimSpace(out.target)
			if t == "" || t == TerminalEdge {
				continue
			}
			nextIdx, ok := stepIndex[t]
			if !ok {
				continue
			}
			if state[nextIdx] == visiting {
				return step.ID, out.field
			}
			if state[nextIdx] == unvisited {
				if cs, cf := dfs(nextIdx); cs != "" {
					return cs, cf
				}
			}
		}
		state[idx] = visited
		return "", ""
	}
	for i := range def.Steps {
		if state[i] == unvisited {
			if cs, cf := dfs(i); cs != "" {
				return cs, cf
			}
		}
	}
	return "", ""
}

// resolveNextStepIndex picks the next step index after curIdx completes.
// In linear workflows without graph edges, execution advances to curIdx+1.
// In graph workflows, explicit edge targets jump directly; empty targets terminate the branch.
func resolveNextStepIndex(def Definition, curIdx int, targetID string) int {
	t := strings.TrimSpace(targetID)
	if t == TerminalEdge {
		return len(def.Steps)
	}
	if t != "" {
		for i, s := range def.Steps {
			if strings.TrimSpace(s.ID) == t {
				return i
			}
		}
		return len(def.Steps)
	}
	if def.IsGraph() {
		return len(def.Steps)
	}
	return curIdx + 1
}

// MarshalDefinitionYAML encodes a Definition cleanly as YAML for export/preview.
func MarshalDefinitionYAML(def Definition) (string, error) {
	b, err := yaml.Marshal(def)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
