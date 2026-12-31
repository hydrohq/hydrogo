package contenttypes

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// Conversion declares a one-click, transactional document conversion from a
// source content type to a target content type (for example Quote -> Order ->
// Delivery Note -> Invoice -> Receipt).
//
//	conversions:
//	  - id: to_invoice
//	    label: Convert to Invoice
//	    target: invoices
//	    from_states: [approved]
//	    source_state: converted
//	    target_state: draft
//	    single: true
//	    fields:
//	      customer: customer
//	      currency: currency
type Conversion struct {
	ID              string                     `json:"id" yaml:"id"`
	Label           string                     `json:"label" yaml:"label"`
	Labels          map[string]string          `json:"labels,omitempty" yaml:"labels,omitempty"`
	Style           string                     `json:"style,omitempty" yaml:"style,omitempty"`
	Confirm         *collections.ConfirmPrompt `json:"confirm,omitempty" yaml:"confirm,omitempty"`
	Target          string                     `json:"target" yaml:"target"`
	FromStates      []string                   `json:"from_states,omitempty" yaml:"from_states,omitempty"`
	SourceState     string                     `json:"source_state,omitempty" yaml:"source_state,omitempty"`
	TargetState     string                     `json:"target_state,omitempty" yaml:"target_state,omitempty"`
	Permission      string                     `json:"permission,omitempty" yaml:"permission,omitempty"`
	When            string                     `json:"when,omitempty" yaml:"when,omitempty"`
	Single          bool                       `json:"single,omitempty" yaml:"single,omitempty"`
	SourceTypeField string                     `json:"source_type_field,omitempty" yaml:"source_type_field,omitempty"`
	SourceIDField   string                     `json:"source_id_field,omitempty" yaml:"source_id_field,omitempty"`
	CopyLines       *bool                      `json:"copy_lines,omitempty" yaml:"copy_lines,omitempty"`
	Fields          map[string]string          `json:"fields,omitempty" yaml:"fields,omitempty"`
	Defaults        map[string]any             `json:"defaults,omitempty" yaml:"defaults,omitempty"`
	Lines           []ConversionLines          `json:"lines,omitempty" yaml:"lines,omitempty"`
}

// ConversionLines explicitly maps a lines field from source to target and
// optionally renames row cell keys (target_cell -> source_cell).
type ConversionLines struct {
	Source string            `json:"source" yaml:"source"`
	Target string            `json:"target" yaml:"target"`
	Cells  map[string]string `json:"cells,omitempty" yaml:"cells,omitempty"`
}

func (c Conversion) shouldCopyLines() bool {
	return c.CopyLines == nil || *c.CopyLines
}

func (d Definition) conversionByID(id string) (Conversion, bool) {
	for _, conv := range d.Conversions {
		if conv.ID == id {
			return conv, true
		}
	}
	return Conversion{}, false
}

func (d Definition) validateConversions(schema collections.Schema) error {
	if len(d.Conversions) == 0 {
		return nil
	}
	seen := map[string]bool{}
	sourceFields := make(map[string]Field, len(d.Fields))
	for _, f := range d.Fields {
		sourceFields[f.ID] = f
	}
	knownStates := map[string]bool{}
	if d.States != nil {
		knownStates[d.States.Initial] = true
		for _, step := range d.States.Transitions {
			knownStates[step.From] = true
			knownStates[step.To] = true
		}
	}
	for _, conv := range d.Conversions {
		if !identifier.MatchString(conv.ID) {
			return fmt.Errorf("%w: conversion id %q must be lowercase letters, digits and underscores", ErrInvalidDefinition, conv.ID)
		}
		if seen[conv.ID] {
			return fmt.Errorf("%w: duplicate conversion id %q", ErrInvalidDefinition, conv.ID)
		}
		seen[conv.ID] = true
		if strings.TrimSpace(conv.Label) == "" {
			return fmt.Errorf("%w: conversion %q label is required", ErrInvalidDefinition, conv.ID)
		}
		if err := collections.ValidateActionStyle(conv.Style); err != nil {
			return fmt.Errorf("%w: conversion %q %v", ErrInvalidDefinition, conv.ID, err)
		}
		if err := collections.ValidateLocaleMap("conversion.labels", conv.Labels, 128); err != nil {
			return fmt.Errorf("%w: conversion %q %v", ErrInvalidDefinition, conv.ID, err)
		}
		if err := conv.Confirm.Validate(); err != nil {
			return fmt.Errorf("%w: conversion %q %v", ErrInvalidDefinition, conv.ID, err)
		}
		if !identifier.MatchString(conv.Target) {
			return fmt.Errorf("%w: conversion %q target %q must be a valid content type id", ErrInvalidDefinition, conv.ID, conv.Target)
		}
		if conv.Permission != "" && (!permissionName.MatchString(conv.Permission) || strings.HasPrefix(conv.Permission, "admin.")) {
			return fmt.Errorf("%w: conversion %q permission %q must look like sales.quote.convert", ErrInvalidDefinition, conv.ID, conv.Permission)
		}
		if len(conv.FromStates) > 0 {
			if d.States == nil {
				return fmt.Errorf("%w: conversion %q from_states requires states on %q", ErrInvalidDefinition, conv.ID, d.ID)
			}
			for _, st := range conv.FromStates {
				if !knownStates[st] {
					return fmt.Errorf("%w: conversion %q references unknown from_state %q", ErrInvalidDefinition, conv.ID, st)
				}
			}
		}
		if conv.SourceState != "" {
			if d.States == nil || !knownStates[conv.SourceState] {
				return fmt.Errorf("%w: conversion %q references unknown source_state %q", ErrInvalidDefinition, conv.ID, conv.SourceState)
			}
		}
		if strings.TrimSpace(conv.When) != "" {
			expr, err := collections.ParseExpr(conv.When)
			if err != nil {
				return fmt.Errorf("%w: conversion %q when: %v", ErrInvalidDefinition, conv.ID, err)
			}
			for _, name := range expr.Fields() {
				if !schemaHasField(schema, name) {
					return fmt.Errorf("%w: conversion %q when references unknown field %q", ErrInvalidDefinition, conv.ID, name)
				}
			}
		}
		for targetField, sourceField := range conv.Fields {
			if !identifier.MatchString(targetField) {
				return fmt.Errorf("%w: conversion %q invalid target field %q", ErrInvalidDefinition, conv.ID, targetField)
			}
			if _, ok := sourceFields[sourceField]; !ok {
				return fmt.Errorf("%w: conversion %q maps unknown source field %q", ErrInvalidDefinition, conv.ID, sourceField)
			}
		}
		for _, lm := range conv.Lines {
			sf, ok := sourceFields[lm.Source]
			if !ok || sf.Kind != "lines" {
				return fmt.Errorf("%w: conversion %q lines source %q must be a lines field on %q", ErrInvalidDefinition, conv.ID, lm.Source, d.ID)
			}
			for _, sc := range lm.Cells {
				if _, ok := lineCellByID(sf, sc); !ok {
					return fmt.Errorf("%w: conversion %q lines source cell %q not found on %q.%s", ErrInvalidDefinition, conv.ID, sc, d.ID, lm.Source)
				}
			}
		}
	}
	return nil
}

// validateConversionLinks validates conversion target types, fields, states,
// and single-conversion backlink fields across the loaded definition set.
func validateConversionLinks(definitions []Definition) error {
	byID := make(map[string]Definition, len(definitions))
	for _, d := range definitions {
		byID[d.ID] = d
	}
	for _, d := range definitions {
		for _, conv := range d.Conversions {
			target, ok := byID[conv.Target]
			if !ok {
				return fmt.Errorf("%w: %s conversion %q references unknown target type %q", ErrInvalidDefinition, d.ID, conv.ID, conv.Target)
			}
			targetFields := make(map[string]Field, len(target.Fields))
			for _, f := range target.Fields {
				targetFields[f.ID] = f
			}
			if conv.TargetState != "" {
				if target.States == nil || !stateExists(target.States, conv.TargetState) {
					return fmt.Errorf("%w: %s conversion %q references unknown target_state %q on %q", ErrInvalidDefinition, d.ID, conv.ID, conv.TargetState, target.ID)
				}
			}
			for targetField := range conv.Fields {
				tf, ok := targetFields[targetField]
				if !ok {
					return fmt.Errorf("%w: %s conversion %q maps unknown target field %q on %q", ErrInvalidDefinition, d.ID, conv.ID, targetField, target.ID)
				}
				if isServerManagedField(target, tf) {
					return fmt.Errorf("%w: %s conversion %q cannot map server-managed target field %q", ErrInvalidDefinition, d.ID, conv.ID, targetField)
				}
			}
			if conv.SourceTypeField != "" {
				if _, ok := targetFields[conv.SourceTypeField]; !ok {
					return fmt.Errorf("%w: %s conversion %q source_type_field %q does not exist on %q", ErrInvalidDefinition, d.ID, conv.ID, conv.SourceTypeField, target.ID)
				}
			}
			if conv.SourceIDField != "" {
				if _, ok := targetFields[conv.SourceIDField]; !ok {
					return fmt.Errorf("%w: %s conversion %q source_id_field %q does not exist on %q", ErrInvalidDefinition, d.ID, conv.ID, conv.SourceIDField, target.ID)
				}
			}
			if conv.Single {
				idField := resolveBacklinkField(target, conv.SourceIDField, "source_id")
				if idField == "" {
					return fmt.Errorf("%w: %s conversion %q has single: true, which requires target %q to define source_id or source_id_field", ErrInvalidDefinition, d.ID, conv.ID, target.ID)
				}
			}
			for _, lm := range conv.Lines {
				tf, ok := targetFields[lm.Target]
				if !ok || tf.Kind != "lines" {
					return fmt.Errorf("%w: %s conversion %q lines target %q must be a lines field on %q", ErrInvalidDefinition, d.ID, conv.ID, lm.Target, target.ID)
				}
				for tc := range lm.Cells {
					if _, ok := lineCellByID(tf, tc); !ok {
						return fmt.Errorf("%w: %s conversion %q lines target cell %q not found on %q.%s", ErrInvalidDefinition, d.ID, conv.ID, tc, target.ID, lm.Target)
					}
				}
			}
		}
	}
	return nil
}

func resolveBacklinkField(target Definition, explicit, fallback string) string {
	if explicit != "" {
		return explicit
	}
	for _, f := range target.Fields {
		if f.ID == fallback && (f.Kind == "text" || f.Kind == "relation") {
			return fallback
		}
	}
	return ""
}

func isServerManagedField(d Definition, f Field) bool {
	if f.Sequence != nil || f.Computed != "" || f.Rollup != nil {
		return true
	}
	if d.States != nil && d.States.Field == f.ID {
		return true
	}
	if d.FXLock != nil && d.FXLock.BaseAmountField == f.ID {
		return true
	}
	for _, other := range d.Fields {
		if other.Kind == "lines" && isLineRollupTarget(other, f.ID) {
			return true
		}
	}
	return false
}

func stateExists(machine *collections.StateMachine, state string) bool {
	if machine == nil {
		return false
	}
	if machine.Initial == state {
		return true
	}
	for _, step := range machine.Transitions {
		if step.From == state || step.To == state {
			return true
		}
	}
	return false
}

func schemaHasField(schema collections.Schema, id string) bool {
	for _, f := range schema.Fields {
		if f.ID == id {
			return true
		}
	}
	return false
}

func (d Definition) adminConversions() []adminstudio.Conversion {
	if len(d.Conversions) == 0 {
		return nil
	}
	out := make([]adminstudio.Conversion, 0, len(d.Conversions))
	for _, conv := range d.Conversions {
		out = append(out, adminstudio.Conversion{
			ID:         conv.ID,
			Label:      conv.Label,
			Labels:     cloneStringMap(conv.Labels),
			Style:      strings.TrimSpace(conv.Style),
			Confirm:    toAdminConfirm(conv.Confirm),
			Target:     conv.Target,
			FromStates: slices.Clone(conv.FromStates),
			Permission: conv.Permission,
			When:       conv.When,
			Single:     conv.Single,
		})
	}
	return out
}
