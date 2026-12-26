package collections

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Declarative master-detail lines are child rows stored inline on the parent
// record, so a parent and its lines are written in one transaction by
// construction. A lines field declares the shape of a row (Fields) and, when
// total_field, quantity_field and unit_price_field are set, the server keeps an
// exact line total on every row: quantity * unit_price, computed with big.Rat
// and rounded half away from zero to the total field's decimals (never float64
// arithmetic). rollup_field names a number field on the same record that
// receives the exact sum of the row totals (or the row count when no total is
// configured); a client value for it is always ignored.
//
// Rows are stored as JSON, so they are plain []any of map[string]any values.

const (
	// MaxLinesFields bounds the cells of one row.
	MaxLinesFields = 32
	// MaxLinesRows bounds the rows of one lines field.
	MaxLinesRows = 500
)

// lineRollupFields lists the parent fields the lines fields total into.
func (s Schema) lineRollupFields() map[string]bool {
	var ids map[string]bool
	for _, field := range s.Fields {
		if field.Kind == Lines && field.RollupField != "" {
			if ids == nil {
				ids = map[string]bool{}
			}
			ids[field.RollupField] = true
		}
	}
	return ids
}

func (s Schema) fieldByID(id string) (Field, bool) {
	for _, field := range s.Fields {
		if field.ID == id {
			return field, true
		}
	}
	return Field{}, false
}

// validateLinesField checks one lines field: its cells, row bounds and the
// total/rollup configuration.
func (s Schema) validateLinesField(field Field) error {
	if field.Unique || field.Localized || field.Sequence != nil || field.Computed != "" ||
		field.Rollup != nil || field.Decimals != nil || field.Relation != "" || field.OnDelete != "" ||
		len(field.Options) > 0 {
		return ErrInvalidSchema
	}
	if len(field.Fields) == 0 || len(field.Fields) > MaxLinesFields {
		return ErrInvalidSchema
	}
	if field.MaxRows != nil && (*field.MaxRows < 1 || *field.MaxRows > MaxLinesRows) {
		return ErrInvalidSchema
	}
	if field.MinRows != nil {
		if *field.MinRows < 0 || *field.MinRows > MaxLinesRows {
			return ErrInvalidSchema
		}
		if field.MaxRows != nil && *field.MinRows > *field.MaxRows {
			return ErrInvalidSchema
		}
	}
	cells := make(map[string]Field, len(field.Fields))
	for _, cell := range field.Fields {
		if err := validateLineCell(cell); err != nil {
			return err
		}
		if _, exists := cells[cell.ID]; exists {
			return ErrInvalidSchema
		}
		cells[cell.ID] = cell
	}
	if field.TotalField == "" {
		if field.QuantityField != "" || field.UnitPriceField != "" {
			return ErrInvalidSchema
		}
	} else {
		total, ok := cells[field.TotalField]
		if !ok || total.Kind != Number || total.Decimals == nil || total.Required {
			return ErrInvalidSchema
		}
		quantity, qok := cells[field.QuantityField]
		unitPrice, pok := cells[field.UnitPriceField]
		if !qok || !pok || quantity.Kind != Number || unitPrice.Kind != Number {
			return ErrInvalidSchema
		}
		if field.TotalField == field.QuantityField || field.TotalField == field.UnitPriceField || field.QuantityField == field.UnitPriceField {
			return ErrInvalidSchema
		}
	}
	if field.RollupField != "" {
		target, ok := s.fieldByID(field.RollupField)
		if !ok || target.Kind != Number || target.Decimals == nil || target.Computed != "" ||
			target.Rollup != nil || target.Sequence != nil || target.Required {
			return ErrInvalidSchema
		}
	}
	return nil
}

// validateLineCell checks one nested row field: a simple kind, no relation, no
// nesting and no server-side behaviour.
func validateLineCell(cell Field) error {
	switch cell.Kind {
	case Text, RichText, Number, Boolean, DateTime, Select, MultiSelect:
	default:
		return ErrInvalidSchema
	}
	if !identifier.MatchString(cell.ID) || strings.TrimSpace(cell.Label) == "" || len(cell.Label) > 128 {
		return ErrInvalidSchema
	}
	if len(cell.Fields) > 0 || cell.Unique || cell.Localized || cell.Indexed || cell.Sequence != nil ||
		cell.Computed != "" || cell.Rollup != nil || cell.Relation != "" || cell.OnDelete != "" {
		return ErrInvalidSchema
	}
	if cell.Decimals != nil && (cell.Kind != Number || *cell.Decimals < 0 || *cell.Decimals > MaxDecimals) {
		return ErrInvalidSchema
	}
	if err := validateLineCellFormat(cell); err != nil {
		return err
	}
	if cell.Min != nil && math.IsNaN(*cell.Min) || cell.Max != nil && math.IsNaN(*cell.Max) ||
		cell.Min != nil && cell.Max != nil && *cell.Min > *cell.Max {
		return ErrInvalidSchema
	}
	if cell.Kind == Select || cell.Kind == MultiSelect {
		if len(cell.Options) == 0 || len(cell.Options) > 100 {
			return ErrInvalidSchema
		}
		options := make(map[string]struct{}, len(cell.Options))
		for _, option := range cell.Options {
			if strings.TrimSpace(option) == "" || len(option) > 256 {
				return ErrInvalidSchema
			}
			if _, exists := options[option]; exists {
				return ErrInvalidSchema
			}
			options[option] = struct{}{}
		}
	} else if len(cell.Options) > 0 {
		return ErrInvalidSchema
	}
	return nil
}

// applyLines validates the incoming rows of every lines field, computes the
// line totals and sets the rollup field. It runs before the computed fields so
// an expression may read the rollup.
func (s Schema) applyLines(clean map[string]any, data map[string]any) error {
	for _, field := range s.Fields {
		if field.Kind != Lines {
			continue
		}
		raw, present := data[field.ID]
		var rows []map[string]any
		if present && raw != nil {
			checked, err := validateLinesRows(field, raw)
			if err != nil {
				return fieldError(field.ID)
			}
			rows = checked
		}
		if len(rows) == 0 && (field.Required || field.MinRows != nil && *field.MinRows > 0) {
			return fieldError(field.ID)
		}
		total := new(big.Rat)
		for _, row := range rows {
			if field.TotalField == "" {
				total.Add(total, big.NewRat(1, 1))
				continue
			}
			amount, err := lineTotal(field, row)
			if err != nil {
				return fieldError(field.ID)
			}
			totalCell, _ := lineCell(field, field.TotalField)
			value, err := ratValue(amount, *totalCell.Decimals)
			if err != nil {
				return fieldError(field.ID)
			}
			row[field.TotalField] = value
			exact, _ := ExactNumber(value)
			total.Add(total, exact)
		}
		if field.RollupField != "" {
			target, _ := s.fieldByID(field.RollupField)
			value, err := ratValue(total, *target.Decimals)
			if err != nil {
				return fieldError(field.RollupField)
			}
			clean[field.RollupField] = value
		}
		if field.TotalField != "" || field.RollupField != "" || len(rows) > 0 || present {
			clean[field.ID] = rowsValue(rows)
		}
	}
	return nil
}

// validateLinesRows validates the rows of one lines field and returns them
// clean: known cells only, each checked by its nested field rules, with any
// client value for the server-computed total removed.
func validateLinesRows(field Field, raw any) ([]map[string]any, error) {
	rows, ok := lineRows(raw)
	if !ok {
		return nil, ErrInvalidRecord
	}
	if len(rows) > MaxLinesRows || field.MaxRows != nil && len(rows) > *field.MaxRows {
		return nil, ErrInvalidRecord
	}
	if field.MinRows != nil && len(rows) < *field.MinRows {
		return nil, ErrInvalidRecord
	}
	clean := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if len(row) > len(field.Fields) {
			return nil, ErrInvalidRecord
		}
		checked := make(map[string]any, len(row))
		for key := range row {
			if _, known := lineCell(field, key); !known {
				return nil, ErrInvalidRecord
			}
		}
		for _, cell := range field.Fields {
			value, present := row[cell.ID]
			if cell.ID == field.TotalField {
				// Always calculated on the server.
				continue
			}
			if !present || value == nil || value == "" {
				if cell.Required {
					return nil, ErrInvalidRecord
				}
				continue
			}
			if err := validateValue(cell, value); err != nil {
				return nil, err
			}
			checked[cell.ID] = storedValue(cell, value)
		}
		clean = append(clean, checked)
	}
	return clean, nil
}

// lineTotal computes quantity * unit_price of one clean row with exact decimal
// arithmetic. A missing quantity or unit price counts as zero.
func lineTotal(field Field, row map[string]any) (*big.Rat, error) {
	product := big.NewRat(1, 1)
	for _, id := range []string{field.QuantityField, field.UnitPriceField} {
		number := new(big.Rat)
		if value, present := row[id]; present {
			exact, ok := ExactNumber(value)
			if !ok {
				return nil, ErrInvalidRecord
			}
			number = exact
		}
		product.Mul(product, number)
	}
	return product, nil
}

// ratValue rounds an exact decimal to places and returns the JSON number to
// store. It refuses values that cannot be held exactly, like the number field
// validation does.
func ratValue(value *big.Rat, places int) (float64, error) {
	rounded := RoundHalfUp(value, places)
	number, err := strconv.ParseFloat(rounded.FloatString(places), 64)
	if err != nil || math.IsInf(number, 0) || math.IsNaN(number) || !fitsDecimals(number, places) {
		return 0, ErrInvalidRecord
	}
	return number, nil
}

func lineCell(field Field, id string) (Field, bool) {
	for _, cell := range field.Fields {
		if cell.ID == id {
			return cell, true
		}
	}
	return Field{}, false
}

// lineRows reads a stored or incoming lines value as rows of cells.
func lineRows(value any) ([]map[string]any, bool) {
	switch typed := value.(type) {
	case []map[string]any:
		return typed, true
	case []any:
		rows := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			row, ok := item.(map[string]any)
			if !ok {
				return nil, false
			}
			rows = append(rows, row)
		}
		return rows, true
	default:
		return nil, false
	}
}

func rowsValue(rows []map[string]any) []any {
	values := make([]any, len(rows))
	for index, row := range rows {
		values[index] = row
	}
	return values
}
