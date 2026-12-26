package contenttypes

import (
	"fmt"
	"strings"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// lineCellKinds are the field kinds a lines row may hold: simple values with
// no relation, no nesting and no server-side behaviour.
var lineCellKinds = []string{"text", "textarea", "richtext", "number", "boolean", "date", "datetime", "select"}

func (d Definition) fieldByID(id string) (Field, bool) {
	for _, field := range d.Fields {
		if field.ID == id {
			return field, true
		}
	}
	return Field{}, false
}

// validateLinesField checks an inline master-detail table (see the package
// documentation).
func (d Definition) validateLinesField(field Field) error {
	if field.Unique || field.Localized || field.Sequence != nil || field.Computed != "" || field.Rollup != nil ||
		field.Decimals != nil || field.Format != "" || field.Currency != "" || field.CurrencyField != "" ||
		field.To != "" || field.Many || field.Widget != "" || field.Searchable ||
		field.Filterable || field.Private || field.ReadOnlyWhen != "" || field.ConditionalField != "" ||
		field.ConditionalValue != nil || len(field.Options) > 0 || field.ValueField != "" || field.OnDelete != "" ||
		field.SearchWeight != 0 {
		return fmt.Errorf("%w: lines field %q takes only rows, min_rows, max_rows and the total/rollup keys", ErrInvalidDefinition, field.ID)
	}
	if len(field.Fields) == 0 || len(field.Fields) > collections.MaxLinesFields {
		return fmt.Errorf("%w: lines field %q needs 1 to %d nested fields", ErrInvalidDefinition, field.ID, collections.MaxLinesFields)
	}
	if field.MaxRows != nil && (*field.MaxRows < 1 || *field.MaxRows > collections.MaxLinesRows) {
		return fmt.Errorf("%w: lines field %q max_rows must be 1 to %d", ErrInvalidDefinition, field.ID, collections.MaxLinesRows)
	}
	if field.MinRows != nil && (*field.MinRows < 0 || *field.MinRows > collections.MaxLinesRows) {
		return fmt.Errorf("%w: lines field %q min_rows must be 0 to %d", ErrInvalidDefinition, field.ID, collections.MaxLinesRows)
	}
	if field.MinRows != nil && field.MaxRows != nil && *field.MinRows > *field.MaxRows {
		return fmt.Errorf("%w: lines field %q min_rows cannot exceed max_rows", ErrInvalidDefinition, field.ID)
	}
	cells := make(map[string]Field, len(field.Fields))
	for _, cell := range field.Fields {
		if err := d.validateLineCell(cell); err != nil {
			return fmt.Errorf("%w: lines field %q: %v", ErrInvalidDefinition, field.ID, err)
		}
		if _, duplicate := cells[cell.ID]; duplicate {
			return fmt.Errorf("%w: lines field %q has duplicate nested field %q", ErrInvalidDefinition, field.ID, cell.ID)
		}
		cells[cell.ID] = cell
	}
	if field.TotalField == "" {
		if field.QuantityField != "" || field.UnitPriceField != "" {
			return fmt.Errorf("%w: lines field %q needs total_field together with quantity_field and unit_price_field", ErrInvalidDefinition, field.ID)
		}
	} else {
		total, ok := cells[field.TotalField]
		if !ok || total.Kind != "number" || total.Decimals == nil || total.Required {
			return fmt.Errorf("%w: lines field %q total_field must name an optional nested number field with decimals", ErrInvalidDefinition, field.ID)
		}
		quantity, qok := cells[field.QuantityField]
		unitPrice, uok := cells[field.UnitPriceField]
		if !qok || !uok || quantity.Kind != "number" || unitPrice.Kind != "number" {
			return fmt.Errorf("%w: lines field %q quantity_field and unit_price_field must name nested number fields", ErrInvalidDefinition, field.ID)
		}
		if field.TotalField == field.QuantityField || field.TotalField == field.UnitPriceField || field.QuantityField == field.UnitPriceField {
			return fmt.Errorf("%w: lines field %q total, quantity and unit price must be different fields", ErrInvalidDefinition, field.ID)
		}
	}
	if field.RollupField != "" {
		target, ok := d.fieldByID(field.RollupField)
		if !ok || target.Kind != "number" || target.Decimals == nil || target.Computed != "" || target.Rollup != nil || target.Sequence != nil || target.ID == field.ID {
			return fmt.Errorf("%w: lines field %q rollup_field must name a plain number field of this type with decimals", ErrInvalidDefinition, field.ID)
		}
	}
	return nil
}

func (d Definition) validateLineCell(cell Field) error {
	if reserved[cell.ID] {
		return fmt.Errorf("nested field id %q is reserved", cell.ID)
	}
	if !oneOf(cell.Kind, lineCellKinds...) {
		return fmt.Errorf("nested field %q has unsupported kind %q", cell.ID, cell.Kind)
	}
	if strings.TrimSpace(cell.Label) == "" {
		return fmt.Errorf("nested field %q needs a label", cell.ID)
	}
	if len(cell.Fields) > 0 || cell.Unique || cell.Localized || cell.Sequence != nil || cell.Computed != "" ||
		cell.Rollup != nil || cell.To != "" || cell.Many || cell.Widget != "" || cell.Searchable || cell.Filterable ||
		cell.List || cell.Private || cell.ReadOnly || cell.ReadOnlyWhen != "" || cell.ConditionalField != "" ||
		cell.ConditionalValue != nil || cell.ValueField != "" || cell.OnDelete != "" || cell.SearchWeight != 0 {
		return fmt.Errorf("nested field %q is a plain value and takes no relations, nesting or server behaviour", cell.ID)
	}
	if cell.Decimals != nil && (cell.Kind != "number" || *cell.Decimals < 0 || *cell.Decimals > collections.MaxDecimals) {
		return fmt.Errorf("nested field %q decimals needs a number field and 0 to %d places", cell.ID, collections.MaxDecimals)
	}
	if err := validateLineCellFormat(cell); err != nil {
		return err
	}
	if cell.Kind == "select" {
		if len(cell.Options) == 0 || len(cell.Options) > 100 {
			return fmt.Errorf("nested select field %q needs 1 to 100 options", cell.ID)
		}
		seen := make(map[string]struct{}, len(cell.Options))
		for _, option := range cell.Options {
			if strings.TrimSpace(option) == "" {
				return fmt.Errorf("nested select field %q has an empty option", cell.ID)
			}
			if _, duplicate := seen[option]; duplicate {
				return fmt.Errorf("nested select field %q has a duplicate option", cell.ID)
			}
			seen[option] = struct{}{}
		}
	} else if len(cell.Options) > 0 {
		return fmt.Errorf("nested field %q: options need a select field", cell.ID)
	}
	for _, perm := range []struct{ key, val string }{
		{"permission", cell.Permission},
		{"read_permission", cell.ReadPermission},
		{"write_permission", cell.WritePermission},
	} {
		if perm.val == "" {
			continue
		}
		if !permissionName.MatchString(perm.val) || strings.HasPrefix(perm.val, "admin.") {
			return fmt.Errorf("nested field %q %s %q must look like crm.margin.read", cell.ID, perm.key, perm.val)
		}
		if d.Public {
			return fmt.Errorf("a public type cannot have field permissions (nested field %q)", cell.ID)
		}
		if cell.Required {
			return fmt.Errorf("nested field %q has a permission, so it cannot be required", cell.ID)
		}
	}
	return nil
}

// applyLinesAdminMetadata copies a lines field's nested columns and bounds into
// its admin studio metadata so the form renders inline master-detail rows.
func applyLinesAdminMetadata(field Field, admin *adminstudio.Field) {
	admin.Kind, admin.Widget = adminstudio.FieldArray, "lines"
	admin.MinRows = field.MinRows
	admin.MaxRows = field.MaxRows
	admin.TotalField = field.TotalField
	admin.QuantityField = field.QuantityField
	admin.UnitPriceField = field.UnitPriceField
	admin.RollupField = field.RollupField
	cells := make([]adminstudio.Field, 0, len(field.Fields))
	for _, cell := range field.Fields {
		readPerm := cell.ReadPermission
		if readPerm == "" {
			readPerm = cell.Permission
		}
		writePerm := cell.WritePermission
		if writePerm == "" {
			writePerm = cell.Permission
		}
		cellAdmin := adminstudio.Field{
			ID:              cell.ID,
			Label:           cell.Label,
			Labels:          cell.Labels,
			Required:        cell.Required,
			Options:         append([]string(nil), cell.Options...),
			Format:          cell.Format,
			Currency:        cell.Currency,
			ReadOnly:        cell.ReadOnly || cell.ID == field.TotalField,
			ReadPermission:  readPerm,
			WritePermission: writePerm,
		}
		switch cell.Kind {
		case "textarea":
			cellAdmin.Kind, cellAdmin.Widget = adminstudio.FieldText, "textarea"
		case "datetime":
			cellAdmin.Kind, cellAdmin.Widget = adminstudio.FieldDate, "datetime-local"
		default:
			cellAdmin.Kind = adminstudio.FieldKind(cell.Kind)
		}
		cells = append(cells, cellAdmin)
	}
	admin.Fields = cells
}
