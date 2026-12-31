package contenttypes

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// Schemas and AdminCollections convert a set of definitions.
func Schemas(definitions []Definition) ([]collections.Schema, error) {
	result := make([]collections.Schema, 0, len(definitions))
	for _, definition := range definitions {
		schema, err := definition.Schema()
		if err != nil {
			return nil, err
		}
		result = append(result, schema)
	}
	if err := linkRollups(result); err != nil {
		return nil, err
	}
	if err := validateConversionLinks(definitions); err != nil {
		return nil, err
	}
	return result, nil
}

// linkRollups checks every rollup against the types it totals and tells those
// types which parents depend on them.
func linkRollups(schemas []collections.Schema) error {
	byID := make(map[string]int, len(schemas))
	for index, schema := range schemas {
		byID[schema.ID] = index
	}
	for _, parent := range schemas {
		for _, field := range parent.Fields {
			if field.Rollup == nil {
				continue
			}
			index, ok := byID[field.Rollup.From]
			if !ok {
				return fmt.Errorf("%w: %s.%s totals unknown type %q", ErrInvalidDefinition, parent.ID, field.ID, field.Rollup.From)
			}
			child := schemas[index]
			via, found := schemaField(child, field.Rollup.Via)
			if !found || via.Kind != collections.Relation || via.Relation != parent.ID {
				return fmt.Errorf("%w: %s.%s needs %s.%s to be a relation to %s", ErrInvalidDefinition, parent.ID, field.ID, child.ID, field.Rollup.Via, parent.ID)
			}
			if field.Rollup.Sum != "" {
				if sum, found := schemaField(child, field.Rollup.Sum); !found || sum.Kind != collections.Number {
					return fmt.Errorf("%w: %s.%s sums %s.%s, which is not a number field", ErrInvalidDefinition, parent.ID, field.ID, child.ID, field.Rollup.Sum)
				}
			}
			if !slices.Contains(schemas[index].RollupParents, parent.ID) {
				schemas[index].RollupParents = append(schemas[index].RollupParents, parent.ID)
			}
		}
	}
	return nil
}

func schemaField(schema collections.Schema, id string) (collections.Field, bool) {
	for _, field := range schema.Fields {
		if field.ID == id {
			return field, true
		}
	}
	return collections.Field{}, false
}

// AdminCollections converts the definitions for the admin. With localize
// false (the site has one locale) localized fields are plain fields.
func AdminCollections(definitions []Definition, localize bool) []adminstudio.Collection {
	result := make([]adminstudio.Collection, 0, len(definitions))
	for _, definition := range definitions {
		collection := definition.AdminCollection()
		if !localize {
			collection.Localization = false
			for index := range collection.Fields {
				collection.Fields[index].Localized = false
			}
		}
		result = append(result, collection)
	}
	return result
}

func readPermissionOr(d Definition, fallback string) string {
	if perm := d.Permissions.For(false); perm != "" {
		return perm
	}
	return fallback
}

// AdminCollection returns the metadata the admin renders its generic
// screens from.
func (d Definition) AdminCollection() adminstudio.Collection {
	recordActions, bulkActions := d.adminActions()
	collection := adminstudio.Collection{
		ID: d.ID, Label: d.Label, Labels: d.Labels, Description: d.Description, Descriptions: d.Descriptions, Group: d.Group, Icon: d.Icon,
		TitleField: d.TitleField, Versioned: true, Revisions: d.Revisions, Localization: d.Localized(),
		Source: adminstudio.SourceContentType, APIPath: AdminAPIPath + "/" + d.ID,
		ReadPermission:  readPermissionOr(d, auth.PermissionContentRead),
		WritePermission: d.Permissions.For(true),
		Actions:         recordActions,
		BulkActions:     bulkActions,
		Conversions:     d.adminConversions(),
		Views:           d.adminViews(),
	}
	if d.Singleton {
		collection.Type = "global"
	}
	if collection.Group == "" {
		collection.Group = "Content"
	}
	if d.States != nil {
		machine := &adminstudio.StateMachine{Field: d.States.Field, Initial: d.States.Initial}
		for _, step := range d.States.Transitions {
			machine.Transitions = append(machine.Transitions, adminstudio.StateTransition{
				From:       step.From,
				To:         step.To,
				Label:      step.Label,
				Labels:     cloneStringMap(step.Labels),
				Style:      strings.TrimSpace(step.Style),
				Confirm:    toAdminConfirm(step.Confirm),
				Permission: step.Permission,
				Inputs:     toAdminActionInputs(step.Inputs),
			})
		}
		if d.States.Amend != nil {
			machine.Amend = &adminstudio.AmendPolicy{
				CancelState: d.States.Amend.CancelState,
				Permission:  d.States.Amend.Permission,
			}
		}
		collection.StateMachine = machine
	}
	var amendedFromField string
	if d.States != nil && d.States.Amend != nil {
		amendedFromField = d.States.Amend.AmendedFromField
		if amendedFromField == "" {
			amendedFromField = "amended_from"
		}
	}
	lineRollups := map[string]bool{}
	for _, field := range d.Fields {
		if field.Kind != "lines" {
			continue
		}
		for _, rID := range []string{field.RollupField, field.NetRollupField, field.TaxRollupField, field.WithholdingRollupField} {
			if rID != "" {
				lineRollups[rID] = true
			}
		}
	}
	if d.FXLock != nil && d.FXLock.BaseAmountField != "" {
		lineRollups[d.FXLock.BaseAmountField] = true
	}
	var fxLockReadOnlyWhen string
	if d.FXLock != nil {
		collection.FXLock = &adminstudio.FXLock{
			CurrencyField:   d.FXLock.CurrencyField,
			FXRateField:     d.FXLock.FXRateField,
			AmountField:     d.FXLock.AmountField,
			BaseAmountField: d.FXLock.BaseAmountField,
			LockStates:      append([]string(nil), d.FXLock.LockStates...),
		}
		if d.States != nil && d.States.Field != "" && len(d.FXLock.LockStates) > 0 {
			parts := make([]string, 0, len(d.FXLock.LockStates))
			for _, st := range d.FXLock.LockStates {
				parts = append(parts, fmt.Sprintf("%s == '%s'", d.States.Field, st))
			}
			fxLockReadOnlyWhen = strings.Join(parts, " || ")
		}
	}
	for _, field := range d.Fields {
		readPerm := field.ReadPermission
		if readPerm == "" {
			readPerm = field.Permission
		}
		writePerm := field.WritePermission
		if writePerm == "" {
			writePerm = field.Permission
		}
		readOnlyWhen := field.ReadOnlyWhen
		if readOnlyWhen == "" && fxLockReadOnlyWhen != "" && d.FXLock != nil && (field.ID == d.FXLock.CurrencyField || field.ID == d.FXLock.FXRateField) {
			readOnlyWhen = fxLockReadOnlyWhen
		}
		admin := adminstudio.Field{
			ID: field.ID, Label: field.Label, Labels: field.Labels,
			Help: field.Help, Helps: cloneStringMap(field.Helps),
			Placeholder: field.Placeholder, Placeholders: cloneStringMap(field.Placeholders),
			Default: field.Default,
			Format:  field.Format, Currency: field.Currency, CurrencyField: field.CurrencyField,
			Required: field.Required, VisibleInList: field.List,
			Searchable: field.Searchable, Filterable: field.Filterable, Private: field.Private, Options: append([]string(nil), field.Options...), OptionLabels: field.OptionLabels,
			Encrypted: field.Encrypted, BlindIndex: field.BlindIndex, ExactMatchOnly: field.Encrypted && field.BlindIndex, NonSortable: field.Encrypted,
			Localized:        field.Localized,
			ReadOnly:         field.ReadOnly || field.Sequence != nil || field.Computed != "" || field.Rollup != nil || lineRollups[field.ID] || (d.States != nil && d.States.Field == field.ID) || (amendedFromField != "" && field.ID == amendedFromField),
			ReadOnlyWhen:     readOnlyWhen,
			ReadPermission:   readPerm,
			WritePermission:  writePerm,
			ConditionalField: field.ConditionalField,
			ConditionalValue: field.ConditionalValue,
		}
		switch field.Kind {
		case "text":
			admin.Kind = adminstudio.FieldText
			switch field.Widget {
			case "media", "textarea":
				admin.Widget = field.Widget
			case "relation":
				admin.Widget = "relation"
				cardinality := "one"
				if field.Many {
					cardinality = "many"
				}
				valueField := strings.TrimSpace(field.ValueField)
				if valueField == "" {
					valueField = "slug"
				}
				admin.Relation = &adminstudio.RelationRef{Collection: field.To, Cardinality: cardinality, ValueField: valueField}
			}
		case "textarea":
			admin.Kind, admin.Widget = adminstudio.FieldText, "textarea"
		case "richtext":
			admin.Kind = adminstudio.FieldRichText
		case "number":
			admin.Kind = adminstudio.FieldNumber
		case "boolean":
			admin.Kind = adminstudio.FieldBoolean
		case "date":
			admin.Kind = adminstudio.FieldDate
		case "datetime":
			admin.Kind, admin.Widget = adminstudio.FieldDate, "datetime-local"
		case "select":
			admin.Kind = adminstudio.FieldSelect
		case "media":
			admin.Kind = adminstudio.FieldMedia
		case "attachment":
			admin.Kind = adminstudio.FieldAttachment
		case "lines":
			applyLinesAdminMetadata(field, &admin)
		case "relation":
			admin.Kind = adminstudio.FieldRelation
			cardinality := "one"
			if field.Many {
				cardinality = "many"
			}
			admin.Relation = &adminstudio.RelationRef{Collection: field.To, Cardinality: cardinality}
		default:
			admin.Kind = adminstudio.FieldKind(field.Kind)
		}
		collection.Fields = append(collection.Fields, admin)
	}
	if d.Drafts {
		collection.Fields = append(collection.Fields, adminstudio.Field{
			ID: StatusField, Label: "Status", Kind: adminstudio.FieldSelect, VisibleInList: true, Filterable: true,
			Options: []string{StatusDraft, StatusPublished},
		})
		collection.Workflow = &adminstudio.Workflow{
			StateField: StatusField,
			States:     []adminstudio.PublicationState{adminstudio.StateDraft, adminstudio.StatePublished},
			Transitions: map[adminstudio.PublicationState][]adminstudio.PublicationState{
				adminstudio.StateDraft:     {adminstudio.StatePublished},
				adminstudio.StatePublished: {adminstudio.StateDraft},
			},
		}
	}
	return collection
}
