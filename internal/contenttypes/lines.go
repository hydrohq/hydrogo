package contenttypes

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/hydrohq/hydrogo/internal/collections"
)

// LinesCopyFromKey is the request payload key that seeds a record's lines from
// another record: {"type": "<collection id>", "id": "<record id>"}. The same
// lines field id is copied from the source record of the named type, in the
// same transaction as the save.
const LinesCopyFromKey = "lines_copy_from"

// errCopyForbidden refuses a copy whose source the caller may not read.
var errCopyForbidden = errors.New("forbidden to copy lines")

type linesCopySource struct {
	Type string
	ID   string
}

// linesCopyFrom reads the optional copy source out of a payload. An absent key
// (or a null value) means no copy.
func linesCopyFrom(payload map[string]any) (linesCopySource, bool, error) {
	raw, present := payload[LinesCopyFromKey]
	if !present || raw == nil {
		return linesCopySource{}, false, nil
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return linesCopySource{}, false, fmt.Errorf("%w: %s must be an object", collections.ErrInvalidRecord, LinesCopyFromKey)
	}
	typeID, _ := object["type"].(string)
	recordID, _ := object["id"].(string)
	if !identifier.MatchString(typeID) || recordID == "" || len(recordID) > 128 {
		return linesCopySource{}, false, fmt.Errorf("%w: %s needs type and id", collections.ErrInvalidRecord, LinesCopyFromKey)
	}
	return linesCopySource{Type: typeID, ID: recordID}, true, nil
}

// lineFields lists the inline master-detail fields of a definition.
func lineFields(definition Definition) []Field {
	var fields []Field
	for _, field := range definition.Fields {
		if field.Kind == "lines" {
			fields = append(fields, field)
		}
	}
	return fields
}

func lineFieldByID(definition Definition, id string) (Field, bool) {
	for _, field := range definition.Fields {
		if field.ID == id && field.Kind == "lines" {
			return field, true
		}
	}
	return Field{}, false
}

func lineCellByID(field Field, id string) (Field, bool) {
	for _, cell := range field.Fields {
		if cell.ID == id {
			return cell, true
		}
	}
	return Field{}, false
}

// lineRows reads a lines value as row objects (the shape of decoded JSON).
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

// copyRows deep-copies rows so filtering or preserving cells never mutates the
// stored record the rows came from.
func copyRows(rows []map[string]any) []map[string]any {
	copied := make([]map[string]any, len(rows))
	for index, row := range rows {
		cells := make(map[string]any, len(row))
		for key, value := range row {
			cells[key] = value
		}
		copied[index] = cells
	}
	return copied
}

// lineDerivedUnreadable reports whether a lines field has a source cell of its
// computed total (quantity, unit price or the total itself) the caller may not
// read. The total and the rollup are derived from those cells, so exposing
// either would let the caller recompute a hidden value, for example a unit
// price from a visible quantity and total.
//
// Fail-closed: a source that is not defined counts as unreadable, because a
// total cannot be attributed to cells the caller is allowed to see.
func isLineRollupTarget(field Field, fieldID string) bool {
	if fieldID == "" {
		return false
	}
	return field.RollupField == fieldID ||
		field.NetRollupField == fieldID ||
		field.TaxRollupField == fieldID ||
		field.WithholdingRollupField == fieldID
}

func isLineDerivedCell(field Field, cellID string) bool {
	if cellID == "" {
		return false
	}
	return cellID == field.TotalField || cellID == field.NetTotalField || cellID == field.TaxTotalField
}

func (a AdminAPI) lineDerivedUnreadable(r *http.Request, field Field) bool {
	if field.TotalField == "" {
		return false
	}
	for _, id := range []string{
		field.QuantityField,
		field.UnitPriceField,
		field.DiscountPctField,
		field.TaxRateField,
		field.WithholdingRateField,
		field.NetTotalField,
		field.TaxTotalField,
		field.TotalField,
	} {
		if id == "" {
			continue
		}
		cell, known := lineCellByID(field, id)
		if !known || !a.fieldReadable(r, cell) {
			return true
		}
	}
	return false
}

// lineRollupHidden reports whether fieldID is the rollup of a lines field whose
// derived total the caller may not see. Aggregates, filters, sorts and group_by
// on such a field would expose the hidden source cells by inference, so every
// one of those paths rejects it.
func (a AdminAPI) lineRollupHidden(r *http.Request, definition Definition, fieldID string) bool {
	for _, field := range lineFields(definition) {
		if isLineRollupTarget(field, fieldID) && a.lineDerivedUnreadable(r, field) {
			return true
		}
	}
	return false
}

// filterLineCells hides, on read, the cells of a lines field whose nested field
// has a read permission the caller lacks. Fail-closed when Can is nil. It
// rewrites the record in place with copies of the rows.
//
// A server-computed line total is derived from the quantity and the unit price,
// and the rollup from the totals, so a caller who may not read either source
// must not see them: the total of such a row and the affected rollup are hidden
// with it, never just the source cell.
func (a AdminAPI) filterLineCells(r *http.Request, definition Definition, record map[string]any) {
	for _, field := range lineFields(definition) {
		raw, present := record[field.ID]
		if !present {
			continue
		}
		rows, ok := lineRows(raw)
		if !ok {
			continue
		}
		hideDerived := a.lineDerivedUnreadable(r, field)
		filtered := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			cells := make(map[string]any, len(row))
			for key, value := range row {
				cell, known := lineCellByID(field, key)
				if known && !a.fieldReadable(r, cell) {
					continue
				}
				if hideDerived && isLineDerivedCell(field, key) {
					continue
				}
				cells[key] = value
			}
			filtered = append(filtered, cells)
		}
		record[field.ID] = rowsValue(filtered)
		if hideDerived {
			for _, rID := range []string{field.RollupField, field.NetRollupField, field.TaxRollupField, field.WithholdingRollupField} {
				if rID != "" {
					delete(record, rID)
				}
			}
		}
	}
}

// protectedLineCells lists the cells of a lines field that carry a read or a
// write permission, the only ones a save has to guard cell by cell.
func protectedLineCells(field Field) []Field {
	var cells []Field
	for _, cell := range field.Fields {
		if cell.Permission != "" || cell.ReadPermission != "" || cell.WritePermission != "" {
			cells = append(cells, cell)
		}
	}
	return cells
}

// lineValueHasProtectedCell reports whether stored rows hold any protected
// cell, so an omitted lines field is carried over instead of dropped.
func lineValueHasProtectedCell(field Field, value any) bool {
	protected := protectedLineCells(field)
	if len(protected) == 0 {
		return false
	}
	rows, ok := lineRows(value)
	if !ok {
		return false
	}
	for _, row := range rows {
		for _, cell := range protected {
			if _, present := row[cell.ID]; present {
				return true
			}
		}
	}
	return false
}

// checkLineWritePermissions enforces write permissions on the cells of every
// lines field in a payload, row by row:
//
//   - a cell of a field the caller cannot write must equal the stored cell at
//     the same row index (carry-over), otherwise 403; a protected cell left out
//     is preserved from the stored row;
//   - a cell of a field the caller cannot read is dropped and its stored value
//     carried over by index, so a hidden value is never overwritten;
//   - a protected cell of a row that does not exist yet is always 403.
//
// An omitted lines field that holds protected cells is carried over whole, so a
// save never silently deletes what the caller may not touch.
//
// The version of the record the carry-over read is returned so the caller can
// bind the save to it: a protected value read here must never be written back
// over a newer record without a conflict.
func (a AdminAPI) checkLineWritePermissions(r *http.Request, definition Definition, id string, payload map[string]any) (int, error) {
	type guardedField struct {
		field     Field
		protected []Field
	}
	var guarded []guardedField
	for _, field := range lineFields(definition) {
		if cells := protectedLineCells(field); len(cells) > 0 {
			guarded = append(guarded, guardedField{field, cells})
		}
	}
	if len(guarded) == 0 {
		return 0, nil
	}
	var stored map[string]any
	version := 0
	if id != "" {
		record, err := a.Service.GetRecord(r.Context(), definition.ID, id)
		if err != nil {
			return 0, err
		}
		stored = record.Data
		version = record.Version
	}
	for _, entry := range guarded {
		field := entry.field
		raw, present := payload[field.ID]
		if !present || raw == nil {
			if stored == nil {
				continue
			}
			value, exists := stored[field.ID]
			if exists && lineValueHasProtectedCell(field, value) {
				rows, ok := lineRows(value)
				if !ok {
					continue
				}
				payload[field.ID] = rowsValue(copyRows(rows))
			}
			continue
		}
		rows, ok := lineRows(raw)
		if !ok {
			// Collections validation answers 422 for a malformed value.
			continue
		}
		var storedRows []map[string]any
		if stored != nil {
			storedRows, _ = lineRows(stored[field.ID])
		}
		for index, row := range rows {
			var storedRow map[string]any
			if index < len(storedRows) {
				storedRow = storedRows[index]
			}
			for _, cell := range entry.protected {
				writable := a.fieldWritable(r, cell)
				readable := a.fieldReadable(r, cell)
				value, sent := row[cell.ID]
				storedValue, hadStored := storedRow[cell.ID]
				if !writable {
					if !sent {
						if hadStored {
							row[cell.ID] = storedValue
						}
						continue
					}
					if !readable {
						return 0, &fieldWriteForbiddenError{fieldID: cell.ID}
					}
					if !hadStored || !fieldValuesEqual(value, storedValue) {
						return 0, &fieldWriteForbiddenError{fieldID: cell.ID}
					}
					continue
				}
				if readable {
					continue
				}
				// Readable to nobody without the permission: a client value is
				// dropped and the stored one carried over.
				delete(row, cell.ID)
				if hadStored {
					row[cell.ID] = storedValue
				}
			}
		}
		payload[field.ID] = rowsValue(rows)
	}
	return version, nil
}

// applyLinesCopyFrom seeds the target record's lines from another record. It
// runs inside the save transaction, so the source read and the target write are
// one transaction. The caller must be allowed to read the source type and own
// the source record when the type restricts access; cells whose source field is
// not readable are dropped, and cells the caller cannot write on the target are
// dropped too (never written blind).
func (a AdminAPI) applyLinesCopyFrom(r *http.Request, service collections.Service, schema collections.Schema, source linesCopySource, payload map[string]any) error {
	sourceDefinition, ok := definitionByID(a.types(), source.Type)
	if !ok {
		return collections.ErrCollectionNotFound
	}
	if !a.allowed(r, sourceDefinition, true, false) {
		return errCopyForbidden
	}
	if subject, restricted := a.restriction(r, sourceDefinition); restricted && !a.owns(r.Context(), sourceDefinition, subject, source.ID) {
		return collections.ErrRecordNotFound
	}
	record, err := service.GetRecord(r.Context(), source.Type, source.ID)
	if err != nil {
		return err
	}
	targetDefinition, ok := definitionByID(a.types(), schema.ID)
	if !ok {
		return collections.ErrCollectionNotFound
	}
	for _, sourceField := range lineFields(sourceDefinition) {
		targetField, ok := lineFieldByID(targetDefinition, sourceField.ID)
		if !ok {
			continue
		}
		rows, ok := lineRows(record.Data[sourceField.ID])
		if !ok {
			continue
		}
		copied := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			cells := make(map[string]any, len(row))
			for key, value := range row {
				if cell, known := lineCellByID(sourceField, key); known && !a.fieldReadable(r, cell) {
					continue
				}
				if cell, known := lineCellByID(targetField, key); known && !a.fieldWritable(r, cell) {
					continue
				}
				cells[key] = value
			}
			copied = append(copied, cells)
		}
		payload[targetField.ID] = rowsValue(copied)
	}
	return nil
}
