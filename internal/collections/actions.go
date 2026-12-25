package collections

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrInvalidAction is returned when a declared action or one of its inputs
	// is malformed.
	ErrInvalidAction = errors.New("invalid action")
	// ErrActionNotFound means the type declares no such action.
	ErrActionNotFound = errors.New("action not found")
	// ErrActionInputInvalid is returned for inputs that do not match the
	// action's schema. The text after ": " names the offending input.
	ErrActionInputInvalid = errors.New("invalid action input")
	// ErrActionForbidden is returned when the caller may not run an action,
	// either because the named permission is missing or the action's
	// condition does not hold for the record.
	ErrActionForbidden = errors.New("action forbidden")
)

const (
	// MaxActions bounds the actions a type may declare.
	MaxActions = 50
	// MaxActionInputs bounds one action's parameters.
	MaxActionInputs = 20
	// DefaultActionInputLength is the longest text input accepted when the
	// action declares no max length.
	DefaultActionInputLength = 4096
)

// ActionScope says which records an action applies to.
type ActionScope string

const (
	// ActionScopeRecord runs on one record.
	ActionScopeRecord ActionScope = "record"
	// ActionScopeBulk runs on a set of records the caller selected.
	ActionScopeBulk ActionScope = "bulk"
)

// ActionInputKind is the type of one action parameter.
type ActionInputKind string

const (
	ActionInputText     ActionInputKind = "text"
	ActionInputNumber   ActionInputKind = "number"
	ActionInputBoolean  ActionInputKind = "boolean"
	ActionInputSelect   ActionInputKind = "select"
	ActionInputDateTime ActionInputKind = "datetime"
)

// ActionInput is one validated parameter of a declarative action. Clients send
// inputs as a flat JSON object keyed by ID; values are checked here before any
// side effect runs, and an unknown key is refused rather than ignored.
type ActionInput struct {
	ID       string          `json:"id" yaml:"id"`
	Label    string          `json:"label" yaml:"label"`
	Kind     ActionInputKind `json:"kind" yaml:"kind"`
	Required bool            `json:"required,omitempty" yaml:"required,omitempty"`
	// Options lists the allowed values of a select input.
	Options []string `json:"options,omitempty" yaml:"options,omitempty"`
	// Min and Max bound a number input.
	Min *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max *float64 `json:"max,omitempty" yaml:"max,omitempty"`
	// MaxLength bounds a text input; zero means DefaultActionInputLength.
	MaxLength int `json:"max_length,omitempty" yaml:"max_length,omitempty"`
}

// Action is a declarative, parameterized action on a collection. Exactly one
// target form is set: Workflow names a durable workflow to start, Handler names
// a Go action registered on the app. Permission guards execution (empty keeps
// the type's write permission) and When is an expression over the record that
// gates the action; a failed condition refuses the action.
type Action struct {
	ID         string            `json:"id"`
	Label      string            `json:"label"`
	Labels     map[string]string `json:"labels,omitempty"`
	Scope      ActionScope       `json:"scope"`
	Permission string            `json:"permission,omitempty"`
	When       string            `json:"when,omitempty"`
	Workflow   string            `json:"workflow,omitempty"`
	Handler    string            `json:"handler,omitempty"`
	Style      string            `json:"style,omitempty"`
	Confirm    *ConfirmPrompt    `json:"confirm,omitempty"`
	Inputs     []ActionInput     `json:"inputs,omitempty"`
}

// validateActionInputs checks a list of inputs for duplicates and bad bounds.
func validateActionInputs(inputs []ActionInput) error {
	if len(inputs) > MaxActionInputs {
		return ErrInvalidAction
	}
	seen := make(map[string]struct{}, len(inputs))
	for _, input := range inputs {
		if err := input.validate(); err != nil {
			return err
		}
		if _, exists := seen[input.ID]; exists {
			return ErrInvalidAction
		}
		seen[input.ID] = struct{}{}
	}
	return nil
}

func (i ActionInput) validate() error {
	switch {
	case !identifier.MatchString(i.ID), strings.TrimSpace(i.Label) == "", len(i.Label) > 128:
		return ErrInvalidAction
	case i.MaxLength < 0 || i.MaxLength > MaxFieldTextBytes:
		return ErrInvalidAction
	}
	if i.Min != nil && i.Max != nil && *i.Min > *i.Max {
		return ErrInvalidAction
	}
	switch i.Kind {
	case ActionInputText:
		if len(i.Options) != 0 || i.Min != nil || i.Max != nil {
			return ErrInvalidAction
		}
	case ActionInputNumber:
		if len(i.Options) != 0 || i.MaxLength != 0 {
			return ErrInvalidAction
		}
	case ActionInputBoolean, ActionInputDateTime:
		if len(i.Options) != 0 || i.Min != nil || i.Max != nil || i.MaxLength != 0 {
			return ErrInvalidAction
		}
	case ActionInputSelect:
		if len(i.Options) == 0 || len(i.Options) > 100 || i.Min != nil || i.Max != nil || i.MaxLength != 0 {
			return ErrInvalidAction
		}
		seen := make(map[string]struct{}, len(i.Options))
		for _, option := range i.Options {
			if strings.TrimSpace(option) == "" || len(option) > 256 {
				return ErrInvalidAction
			}
			if _, exists := seen[option]; exists {
				return ErrInvalidAction
			}
			seen[option] = struct{}{}
		}
	default:
		return ErrInvalidAction
	}
	return nil
}

// ValidateInputs checks values against the action's declared inputs and
// returns the canonical values to hand to the target. It fails closed: an
// unknown input, a wrong type, a value outside its bounds or a missing
// required input is an error, and a nil value counts as missing.
func (a Action) ValidateInputs(values map[string]any) (map[string]any, error) {
	clean := make(map[string]any, len(values))
	declared := make(map[string]ActionInput, len(a.Inputs))
	for _, input := range a.Inputs {
		declared[input.ID] = input
	}
	for id, value := range values {
		input, ok := declared[id]
		if !ok {
			return nil, fmt.Errorf("%w: unknown input %q", ErrActionInputInvalid, id)
		}
		if value == nil {
			continue
		}
		cleaned, err := input.validateValue(value)
		if err != nil {
			return nil, err
		}
		clean[id] = cleaned
	}
	for _, input := range a.Inputs {
		if !input.Required {
			continue
		}
		if _, ok := clean[input.ID]; !ok {
			return nil, fmt.Errorf("%w: %s is required", ErrActionInputInvalid, input.ID)
		}
	}
	return clean, nil
}

func (i ActionInput) validateValue(value any) (any, error) {
	invalid := func() (any, error) {
		return nil, fmt.Errorf("%w: %s must be a %s", ErrActionInputInvalid, i.ID, i.Kind)
	}
	switch i.Kind {
	case ActionInputText:
		text, ok := value.(string)
		if !ok {
			return invalid()
		}
		limit := i.MaxLength
		if limit == 0 {
			limit = DefaultActionInputLength
		}
		if len(text) > limit || (i.Required && strings.TrimSpace(text) == "") {
			return nil, fmt.Errorf("%w: %s is out of bounds", ErrActionInputInvalid, i.ID)
		}
		return text, nil
	case ActionInputNumber:
		number, ok := numeric(value)
		if !ok || i.Min != nil && number < *i.Min || i.Max != nil && number > *i.Max {
			return nil, fmt.Errorf("%w: %s is out of bounds", ErrActionInputInvalid, i.ID)
		}
		return number, nil
	case ActionInputBoolean:
		flag, ok := value.(bool)
		if !ok {
			return invalid()
		}
		return flag, nil
	case ActionInputDateTime:
		text, ok := value.(string)
		if !ok {
			return invalid()
		}
		if _, err := time.Parse(time.RFC3339, text); err != nil {
			return nil, fmt.Errorf("%w: %s must be an RFC 3339 time", ErrActionInputInvalid, i.ID)
		}
		return text, nil
	case ActionInputSelect:
		text, ok := value.(string)
		if !ok || !contains(i.Options, text) {
			return nil, fmt.Errorf("%w: %s is not an allowed value", ErrActionInputInvalid, i.ID)
		}
		return text, nil
	default:
		return invalid()
	}
}

// validateActions checks every declared action of the type.
func (s Schema) validateActions() error {
	if len(s.Actions) > MaxActions {
		return ErrInvalidAction
	}
	seen := make(map[string]struct{}, len(s.Actions))
	for _, action := range s.Actions {
		if err := s.validateAction(action); err != nil {
			return err
		}
		if _, exists := seen[action.ID]; exists {
			return ErrInvalidAction
		}
		seen[action.ID] = struct{}{}
	}
	return nil
}

func (s Schema) validateAction(action Action) error {
	if !identifier.MatchString(action.ID) || strings.TrimSpace(action.Label) == "" || len(action.Label) > 128 {
		return ErrInvalidAction
	}
	if action.Scope != ActionScopeRecord && action.Scope != ActionScopeBulk {
		return ErrInvalidAction
	}
	if (strings.TrimSpace(action.Workflow) == "") == (strings.TrimSpace(action.Handler) == "") {
		return ErrInvalidAction
	}
	if action.Workflow != "" && !identifier.MatchString(action.Workflow) {
		return ErrInvalidAction
	}
	if action.Handler != "" && (!identifier.MatchString(strings.SplitN(action.Handler, ".", 2)[0]) || len(action.Handler) > 128) {
		return ErrInvalidAction
	}
	if action.Permission != "" && !permissionName.MatchString(action.Permission) {
		return ErrInvalidAction
	}
	if action.When != "" && s.condition(action.When) != nil {
		return ErrInvalidAction
	}
	if err := ValidateActionStyle(action.Style); err != nil {
		return ErrInvalidAction
	}
	if err := ValidateLocaleMap("action.labels", action.Labels, maxLabelLen); err != nil {
		return ErrInvalidAction
	}
	if err := action.Confirm.Validate(); err != nil {
		return ErrInvalidAction
	}
	return validateActionInputs(action.Inputs)
}

// ActionByID returns the declared action with that ID.
func (s Schema) ActionByID(id string) (Action, bool) {
	for _, action := range s.Actions {
		if action.ID == id {
			return action, true
		}
	}
	return Action{}, false
}

// ActionHolds reports whether the action's When condition holds for the
// record data. An unreadable condition fails closed.
func (a Action) ActionHolds(data map[string]any) (bool, error) {
	if strings.TrimSpace(a.When) == "" {
		return true, nil
	}
	ok, err := holds(a.When, data)
	if err != nil {
		return false, fmt.Errorf("%w: condition could not be evaluated", ErrActionForbidden)
	}
	if !ok {
		return false, fmt.Errorf("%w: condition does not hold", ErrActionForbidden)
	}
	return true, nil
}
