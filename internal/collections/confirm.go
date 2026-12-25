package collections

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	maxConfirmTitle       = 200
	maxConfirmMessage     = 500
	maxConfirmButton      = 80
	maxConfirmRequireText = 64
	maxLabelLen           = 128
)

// ValidateActionStyle checks an optional semantic button/dialog style.
func ValidateActionStyle(style string) error {
	switch strings.TrimSpace(style) {
	case "", "default", "primary", "danger":
		return nil
	default:
		return fmt.Errorf("invalid style %q (expected default, primary, or danger)", style)
	}
}

// ValidateLocaleMap checks that a localized label map uses non-empty keys and bounded values.
func ValidateLocaleMap(name string, m map[string]string, maxLen int) error {
	for k, v := range m {
		if strings.TrimSpace(k) == "" {
			return fmt.Errorf("%s contains an empty locale key", name)
		}
		if len(v) > maxLen {
			return fmt.Errorf("%s[%q] exceeds max length %d", name, k, maxLen)
		}
	}
	return nil
}

// ConfirmPrompt configures an optional confirmation dialog on declarative
// actions, state transitions, and document conversions.
//
// In YAML it accepts either a shorthand boolean (`confirm: true` / `false`) or
// a mapping with localized titles, messages, button labels, style, and an
// optional typed confirmation token (`require_text`).
type ConfirmPrompt struct {
	Enabled     bool              `json:"enabled" yaml:"-"`
	Title       string            `json:"title,omitempty" yaml:"title,omitempty"`
	Titles      map[string]string `json:"titles,omitempty" yaml:"titles,omitempty"`
	Message     string            `json:"message,omitempty" yaml:"message,omitempty"`
	Messages    map[string]string `json:"messages,omitempty" yaml:"messages,omitempty"`
	Button      string            `json:"button,omitempty" yaml:"button,omitempty"`
	Buttons     map[string]string `json:"buttons,omitempty" yaml:"buttons,omitempty"`
	Style       string            `json:"style,omitempty" yaml:"style,omitempty"`
	RequireText string            `json:"require_text,omitempty" yaml:"require_text,omitempty"`
}

// UnmarshalYAML decodes either a boolean shorthand or a strict mapping.
func (c *ConfirmPrompt) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode && value.Tag == "!!bool" {
		var enabled bool
		if err := value.Decode(&enabled); err != nil {
			return err
		}
		*c = ConfirmPrompt{Enabled: enabled}
		return nil
	}
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("confirm must be a boolean or mapping")
	}

	var parsed ConfirmPrompt
	parsed.Enabled = true
	for i := 0; i < len(value.Content); i += 2 {
		key := value.Content[i].Value
		val := value.Content[i+1]
		switch key {
		case "title":
			if err := val.Decode(&parsed.Title); err != nil {
				return fmt.Errorf("confirm.title: %w", err)
			}
		case "titles":
			if err := val.Decode(&parsed.Titles); err != nil {
				return fmt.Errorf("confirm.titles: %w", err)
			}
		case "message":
			if err := val.Decode(&parsed.Message); err != nil {
				return fmt.Errorf("confirm.message: %w", err)
			}
		case "messages":
			if err := val.Decode(&parsed.Messages); err != nil {
				return fmt.Errorf("confirm.messages: %w", err)
			}
		case "button":
			if err := val.Decode(&parsed.Button); err != nil {
				return fmt.Errorf("confirm.button: %w", err)
			}
		case "buttons":
			if err := val.Decode(&parsed.Buttons); err != nil {
				return fmt.Errorf("confirm.buttons: %w", err)
			}
		case "style":
			if err := val.Decode(&parsed.Style); err != nil {
				return fmt.Errorf("confirm.style: %w", err)
			}
		case "require_text":
			if err := val.Decode(&parsed.RequireText); err != nil {
				return fmt.Errorf("confirm.require_text: %w", err)
			}
		default:
			return fmt.Errorf("confirm: unknown field %q", key)
		}
	}
	*c = parsed
	return nil
}

// Validate checks bounds and style of the confirmation prompt.
func (c *ConfirmPrompt) Validate() error {
	if c == nil {
		return nil
	}
	if len(c.Title) > maxConfirmTitle {
		return fmt.Errorf("confirm title exceeds %d characters", maxConfirmTitle)
	}
	if len(c.Message) > maxConfirmMessage {
		return fmt.Errorf("confirm message exceeds %d characters", maxConfirmMessage)
	}
	if len(c.Button) > maxConfirmButton {
		return fmt.Errorf("confirm button exceeds %d characters", maxConfirmButton)
	}
	if len(c.RequireText) > maxConfirmRequireText {
		return fmt.Errorf("confirm require_text exceeds %d characters", maxConfirmRequireText)
	}
	if strings.TrimSpace(c.Style) != "" && c.Style != "primary" && c.Style != "danger" {
		return fmt.Errorf("invalid confirm style %q (expected primary or danger)", c.Style)
	}
	if err := ValidateLocaleMap("confirm.titles", c.Titles, maxConfirmTitle); err != nil {
		return err
	}
	if err := ValidateLocaleMap("confirm.messages", c.Messages, maxConfirmMessage); err != nil {
		return err
	}
	return ValidateLocaleMap("confirm.buttons", c.Buttons, maxConfirmButton)
}
