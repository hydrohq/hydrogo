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
// exact line total on every row using big.Rat (never float64 arithmetic),
// rounded half away from zero to each output field's decimals. Optional
// discount_pct_field, tax_rate_field, withholding_rate_field, net_total_field,
// tax_total_field, net_rollup_field, tax_rollup_field and
// withholding_rollup_field extend the same exact pipeline:
//
//	grossBase   = quantity * unit_price
//	net         = grossBase * (100 - discount_pct) / 100
//	tax         = net * tax_rate / 100
//	withholding = tax * withholding_rate / 100
//	lineTotal   = net + tax - withholding
//
// Rows are stored as JSON, so they are plain []any of map[string]any values.

const (
	// MaxLinesFields bounds the cells of one row.
	MaxLinesFields = 32
	// MaxLinesRows bounds the rows of one lines field.
	MaxLinesRows = 500
)

var (
	ratZero    = big.NewRat(0, 1)
	ratHundred = big.NewRat(100, 1)
)

// lineRollupFields lists all parent fields populated by lines fields.
func (s Schema) lineRollupFields() map[string]bool {
	var ids map[string]bool
	add := func(id string) {
		if id == "" {
			return
		}
		if ids == nil {
			ids = map[string]bool{}
		}
		ids[id] = true
	}
	for _, field := range s.Fields {
		if field.Kind != Lines {
			continue
		}
		add(field.RollupField)
		add(field.NetRollupField)
		add(field.TaxRollupField)
		add(field.WithholdingRollupField)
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

func hasExtendedLineMath(field Field) bool {
	return field.DiscountPctField != "" ||
		field.TaxRateField != "" ||
		field.WithholdingRateField != "" ||
		field.NetTotalField != "" ||
		field.TaxTotalField != "" ||
		field.NetRollupField != "" ||
		field.TaxRollupField != "" ||
		field.WithholdingRollupField != ""
}

// validateLinesField checks one lines field: its cells, row bounds and the
// total/tax/discount/rollup configuration.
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
		if field.QuantityField != "" || field.UnitPriceField != "" || hasExtendedLineMath(field) {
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
		outputIDs := map[string]struct{}{field.TotalField: {}}
		for _, outID := range []string{field.NetTotalField, field.TaxTotalField} {
			if outID == "" {
				continue
			}
			cell, cok := cells[outID]
			if !cok || cell.Kind != Number || cell.Decimals == nil || cell.Required {
				return ErrInvalidSchema
			}
			if _, dup := outputIDs[outID]; dup || outID == field.QuantityField || outID == field.UnitPriceField {
				return ErrInvalidSchema
			}
			outputIDs[outID] = struct{}{}
		}
		for _, rateID := range []string{field.DiscountPctField, field.TaxRateField, field.WithholdingRateField} {
			if rateID == "" {
				continue
			}
			cell, cok := cells[rateID]
			if !cok || cell.Kind != Number {
				return ErrInvalidSchema
			}
			if _, isOut := outputIDs[rateID]; isOut {
				return ErrInvalidSchema
			}
		}
	}
	seenRollups := map[string]struct{}{}
	for _, rID := range []string{field.RollupField, field.NetRollupField, field.TaxRollupField, field.WithholdingRollupField} {
		if rID == "" {
			continue
		}
		if _, dup := seenRollups[rID]; dup {
			return ErrInvalidSchema
		}
		target, ok := s.fieldByID(rID)
		if !ok || target.Kind != Number || target.Decimals == nil || target.Computed != "" ||
			target.Rollup != nil || target.Sequence != nil || target.Required {
			return ErrInvalidSchema
		}
		seenRollups[rID] = struct{}{}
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
// exact line net/tax/withholding/total values and sets the rollup fields. It
// runs before computed fields and FX conversion so expressions may read rollups.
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
		netSum := new(big.Rat)
		taxSum := new(big.Rat)
		withholdingSum := new(big.Rat)
		for _, row := range rows {
			if field.TotalField == "" {
				total.Add(total, big.NewRat(1, 1))
				continue
			}
			amounts, err := lineAmounts(field, row)
			if err != nil {
				return fieldError(field.ID)
			}
			if field.NetTotalField != "" {
				netCell, _ := lineCell(field, field.NetTotalField)
				netVal, err := ratValue(amounts.net, *netCell.Decimals)
				if err != nil {
					return fieldError(field.ID)
				}
				row[field.NetTotalField] = netVal
				exactNet, _ := ExactNumber(netVal)
				netSum.Add(netSum, exactNet)
			} else {
				netSum.Add(netSum, amounts.net)
			}
			if field.TaxTotalField != "" {
				taxCell, _ := lineCell(field, field.TaxTotalField)
				taxVal, err := ratValue(amounts.tax, *taxCell.Decimals)
				if err != nil {
					return fieldError(field.ID)
				}
				row[field.TaxTotalField] = taxVal
				exactTax, _ := ExactNumber(taxVal)
				taxSum.Add(taxSum, exactTax)
			} else {
				taxSum.Add(taxSum, amounts.tax)
			}
			withholdingSum.Add(withholdingSum, amounts.withholding)

			totalCell, _ := lineCell(field, field.TotalField)
			value, err := ratValue(amounts.total, *totalCell.Decimals)
			if err != nil {
				return fieldError(field.ID)
			}
			row[field.TotalField] = value
			exact, _ := ExactNumber(value)
			total.Add(total, exact)
		}
		if err := s.assignLineRollup(clean, field.RollupField, total); err != nil {
			return err
		}
		if err := s.assignLineRollup(clean, field.NetRollupField, netSum); err != nil {
			return err
		}
		if err := s.assignLineRollup(clean, field.TaxRollupField, taxSum); err != nil {
			return err
		}
		if err := s.assignLineRollup(clean, field.WithholdingRollupField, withholdingSum); err != nil {
			return err
		}
		if field.TotalField != "" || field.RollupField != "" || len(rows) > 0 || present {
			clean[field.ID] = rowsValue(rows)
		}
	}
	return nil
}

func (s Schema) assignLineRollup(clean map[string]any, fieldID string, sum *big.Rat) error {
	if fieldID == "" {
		return nil
	}
	target, _ := s.fieldByID(fieldID)
	value, err := ratValue(sum, *target.Decimals)
	if err != nil {
		return fieldError(fieldID)
	}
	clean[fieldID] = value
	return nil
}

func isServerComputedLineCell(field Field, cellID string) bool {
	if cellID == "" {
		return false
	}
	return cellID == field.TotalField || cellID == field.NetTotalField || cellID == field.TaxTotalField
}

func isPercentLineCell(field Field, cellID string) bool {
	if cellID == "" {
		return false
	}
	return cellID == field.DiscountPctField || cellID == field.TaxRateField || cellID == field.WithholdingRateField
}

// validateLinesRows validates the rows of one lines field and returns them
// clean: known cells only, each checked by its nested field rules, with any
// client value for server-computed totals removed.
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
			if isServerComputedLineCell(field, cell.ID) {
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
			stored := storedValue(cell, value)
			if isPercentLineCell(field, cell.ID) {
				pct, exactOK := ExactNumber(stored)
				if !exactOK || pct.Cmp(ratZero) < 0 || pct.Cmp(ratHundred) > 0 {
					return nil, ErrInvalidRecord
				}
			}
			checked[cell.ID] = stored
		}
		clean = append(clean, checked)
	}
	return clean, nil
}

type lineBreakdown struct {
	net         *big.Rat
	tax         *big.Rat
	withholding *big.Rat
	total       *big.Rat
}

func readRowRat(row map[string]any, id string) (*big.Rat, error) {
	if id == "" {
		return new(big.Rat), nil
	}
	value, present := row[id]
	if !present || value == nil {
		return new(big.Rat), nil
	}
	exact, ok := ExactNumber(value)
	if !ok {
		return nil, ErrInvalidRecord
	}
	return exact, nil
}

// lineAmounts computes exact decimal net, tax, withholding, and total values
// for one validated row using *big.Rat (zero float64 arithmetic).
func lineAmounts(field Field, row map[string]any) (lineBreakdown, error) {
	qty, err := readRowRat(row, field.QuantityField)
	if err != nil {
		return lineBreakdown{}, err
	}
	unitPrice, err := readRowRat(row, field.UnitPriceField)
	if err != nil {
		return lineBreakdown{}, err
	}
	grossBase := new(big.Rat).Mul(qty, unitPrice)

	net := new(big.Rat).Set(grossBase)
	if field.DiscountPctField != "" {
		discPct, err := readRowRat(row, field.DiscountPctField)
		if err != nil {
			return lineBreakdown{}, err
		}
		factor := new(big.Rat).Sub(ratHundred, discPct)
		factor.Quo(factor, ratHundred)
		net.Mul(grossBase, factor)
	}

	tax := new(big.Rat)
	if field.TaxRateField != "" {
		taxRate, err := readRowRat(row, field.TaxRateField)
		if err != nil {
			return lineBreakdown{}, err
		}
		tax.Mul(net, taxRate)
		tax.Quo(tax, ratHundred)
	}

	withholding := new(big.Rat)
	if field.WithholdingRateField != "" {
		withRate, err := readRowRat(row, field.WithholdingRateField)
		if err != nil {
			return lineBreakdown{}, err
		}
		withholding.Mul(tax, withRate)
		withholding.Quo(withholding, ratHundred)
	}

	total := new(big.Rat).Add(net, tax)
	total.Sub(total, withholding)
	return lineBreakdown{net: net, tax: tax, withholding: withholding, total: total}, nil
}

// lineTotal computes quantity * unit_price (with optional discount/tax/withholding)
// of one clean row with exact decimal arithmetic.
func lineTotal(field Field, row map[string]any) (*big.Rat, error) {
	b, err := lineAmounts(field, row)
	if err != nil {
		return nil, err
	}
	return b.total, nil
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
