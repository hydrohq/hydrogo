package contenttypes

import (
	"fmt"
	"strings"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/collections"
)

const (
	maxFieldHelp        = 300
	maxFieldPlaceholder = 128
)

func (d Definition) validateFieldUX() error {
	stateField := ""
	if d.States != nil {
		stateField = d.States.Field
	}
	for _, field := range d.Fields {
		if len(field.Help) > maxFieldHelp {
			return fmt.Errorf("%w: field %q help exceeds %d characters", ErrInvalidDefinition, field.ID, maxFieldHelp)
		}
		if len(field.Placeholder) > maxFieldPlaceholder {
			return fmt.Errorf("%w: field %q placeholder exceeds %d characters", ErrInvalidDefinition, field.ID, maxFieldPlaceholder)
		}
		if err := collections.ValidateLocaleMap(field.ID+".helps", field.Helps, maxFieldHelp); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidDefinition, err)
		}
		if err := collections.ValidateLocaleMap(field.ID+".placeholders", field.Placeholders, maxFieldPlaceholder); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidDefinition, err)
		}
		if field.Default != nil {
			if err := validateFieldDefault(field, stateField); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidDefinition, err)
			}
		}
	}
	return nil
}

func validateFieldDefault(field Field, stateField string) error {
	if field.Sequence != nil || field.Computed != "" || field.Rollup != nil ||
		field.Kind == "lines" || field.Kind == "attachment" ||
		field.Unique || field.ReadOnly || (stateField != "" && field.ID == stateField) {
		return fmt.Errorf("field %q cannot declare default", field.ID)
	}
	switch field.Kind {
	case "text", "textarea", "richtext", "media", "date", "datetime":
		if _, ok := field.Default.(string); !ok {
			return fmt.Errorf("field %q default must be a string", field.ID)
		}
	case "select":
		s, ok := field.Default.(string)
		if !ok {
			return fmt.Errorf("field %q default must be a string", field.ID)
		}
		if !oneOf(s, field.Options...) {
			return fmt.Errorf("field %q default %q is not in options", field.ID, s)
		}
	case "number":
		num, ok := toFloat64(field.Default)
		if !ok {
			return fmt.Errorf("field %q default must be a number", field.ID)
		}
		if field.Min != nil && num < *field.Min {
			return fmt.Errorf("field %q default %v is below min %v", field.ID, num, *field.Min)
		}
		if field.Max != nil && num > *field.Max {
			return fmt.Errorf("field %q default %v exceeds max %v", field.ID, num, *field.Max)
		}
	case "boolean":
		if _, ok := field.Default.(bool); !ok {
			return fmt.Errorf("field %q default must be a boolean", field.ID)
		}
	case "relation":
		if field.Many {
			switch v := field.Default.(type) {
			case []any:
				for _, item := range v {
					if _, ok := item.(string); !ok {
						return fmt.Errorf("field %q default entries must be strings", field.ID)
					}
				}
			case []string:
			default:
				return fmt.Errorf("field %q default must be a string list", field.ID)
			}
		} else {
			if _, ok := field.Default.(string); !ok {
				return fmt.Errorf("field %q default must be a string", field.ID)
			}
		}
	}
	return nil
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	case float32:
		return float64(n), true
	default:
		return 0, false
	}
}

func cloneStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func toAdminConfirm(c *collections.ConfirmPrompt) *adminstudio.ConfirmPrompt {
	if c == nil {
		return nil
	}
	return &adminstudio.ConfirmPrompt{
		Enabled:     c.Enabled,
		Title:       c.Title,
		Titles:      cloneStringMap(c.Titles),
		Message:     c.Message,
		Messages:    cloneStringMap(c.Messages),
		Button:      c.Button,
		Buttons:     cloneStringMap(c.Buttons),
		Style:       strings.TrimSpace(c.Style),
		RequireText: c.RequireText,
	}
}
