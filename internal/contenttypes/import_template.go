package contenttypes

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/xlsx"
)

var errUnsupportedTemplateFormat = errors.New("unsupported template format")

func isImportableField(definition Definition, field Field) bool {
	if field.ReadOnly || isBulkServerManagedField(definition, field) {
		return false
	}
	if definition.States != nil && definition.States.Amend != nil && definition.States.Amend.AmendedFromField == field.ID {
		return false
	}
	return true
}

func (a AdminAPI) importColumns(r *http.Request, definition Definition) []Field {
	columns := make([]Field, 0, len(definition.Fields))
	for _, field := range definition.Fields {
		if isImportableField(definition, field) && a.fieldReadable(r, field) && a.fieldWritable(r, field) {
			columns = append(columns, field)
		}
	}
	return columns
}

// BuildImportTemplate builds a dynamic header row and optional schema-driven
// example rows for the given content type definition.
func BuildImportTemplate(definition Definition, includeExamples bool, readable func(Field) bool) [][]string {
	columns := make([]Field, 0, len(definition.Fields))
	header := make([]string, 0, len(definition.Fields))
	for _, field := range definition.Fields {
		if !isImportableField(definition, field) {
			continue
		}
		if readable != nil && !readable(field) {
			continue
		}
		columns = append(columns, field)
		header = append(header, field.ID)
	}
	rows := [][]string{header}
	if !includeExamples || len(columns) == 0 {
		return rows
	}
	for sampleIndex := 1; sampleIndex <= 2; sampleIndex++ {
		row := make([]string, 0, len(columns))
		for _, field := range columns {
			value := exampleCellValue(field, sampleIndex)
			// A calendar's example slot must be a forward interval or the
			// product's own template would fail its own dry-run.
			if cal := definition.calendarView(); cal != nil && field.Kind == "datetime" {
				switch field.ID {
				case cal.StartsAt:
					value = fmt.Sprintf("2026-01-%02dT10:00", 14+sampleIndex)
				case cal.EndsAt:
					value = fmt.Sprintf("2026-01-%02dT11:00", 14+sampleIndex)
				}
			}
			row = append(row, value)
		}
		rows = append(rows, row)
	}
	return rows
}

// WriteImportTemplate writes a dynamic CSV or XLSX import template to dst.
func WriteImportTemplate(dst io.Writer, definition Definition, format string, includeExamples bool, readable func(Field) bool) error {
	rows := BuildImportTemplate(definition, includeExamples, readable)
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "csv":
		out := csv.NewWriter(dst)
		for rowIdx, row := range rows {
			if rowIdx > 0 {
				safe := make([]string, len(row))
				for i, cell := range row {
					safe[i] = csvCell(cell)
				}
				row = safe
			}
			if err := out.Write(row); err != nil {
				return err
			}
		}
		out.Flush()
		return out.Error()
	case "xlsx":
		return xlsx.Write(dst, rows)
	default:
		return errUnsupportedTemplateFormat
	}
}

func exampleCellValue(field Field, sampleIndex int) string {
	switch field.Kind {
	case "text", "textarea":
		if field.Kind == "text" {
			switch field.Format {
			case "email":
				return fmt.Sprintf("example%d@example.com", sampleIndex)
			case "phone":
				return fmt.Sprintf("+1555010%04d", sampleIndex)
			case "url":
				return fmt.Sprintf("https://example.com/%s-%d", field.ID, sampleIndex)
			}
		}
		base := strings.TrimSpace(field.Label)
		if base == "" {
			base = field.ID
		}
		return fmt.Sprintf("Example %s %d", base, sampleIndex)
	case "richtext":
		return fmt.Sprintf("Example %s %d", field.ID, sampleIndex)
	case "number":
		val := float64(sampleIndex * 10)
		if field.Format == "rating" {
			val = float64(((sampleIndex - 1) % 5) + 1)
		}
		if field.Min != nil && val < *field.Min {
			val = *field.Min
		}
		if field.Max != nil && val > *field.Max {
			val = *field.Max
		}
		if field.Decimals != nil && *field.Decimals >= 0 {
			return strconv.FormatFloat(val, 'f', *field.Decimals, 64)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case "boolean":
		if sampleIndex%2 == 1 {
			return "true"
		}
		return "false"
	case "date":
		return fmt.Sprintf("2026-01-%02d", 14+sampleIndex)
	case "datetime":
		return fmt.Sprintf("2026-01-%02dT10:00", 14+sampleIndex)
	case "lines":
		rowCount := 1
		if field.MinRows != nil && *field.MinRows > rowCount {
			rowCount = *field.MinRows
		}
		rows := make([]map[string]any, 0, rowCount)
		for i := 0; i < rowCount; i++ {
			rows = append(rows, exampleLineRow(field, sampleIndex+i))
		}
		encoded, _ := json.Marshal(rows)
		return string(encoded)
	case "select":
		if len(field.Options) == 0 {
			return ""
		}
		return field.Options[(sampleIndex-1)%len(field.Options)]
	case "media":
		return fmt.Sprintf("media_example_%d", sampleIndex)
	case "relation":
		// Related record IDs are specific to a project, so a generated example
		// leaves the relation empty instead of a placeholder that would fail
		// its own dry-run. The column stays in the header for real IDs.
		return ""
	default:
		return fmt.Sprintf("example_%d", sampleIndex)
	}
}

// exampleLineRow builds one valid nested row for a lines field example. The
// server-calculated total cell is left out, as a client cannot set it.
func exampleLineRow(field Field, sampleIndex int) map[string]any {
	row := make(map[string]any, len(field.Fields))
	for _, cell := range field.Fields {
		if isLineDerivedCell(field, cell.ID) {
			continue
		}
		row[cell.ID] = exampleLineCellValue(cell, sampleIndex)
	}
	return row
}

func exampleLineCellValue(cell Field, sampleIndex int) any {
	switch cell.Kind {
	case "number":
		val := float64(sampleIndex * 10)
		if cell.Format == "rating" {
			val = float64(((sampleIndex - 1) % 5) + 1)
		}
		if cell.Min != nil && val < *cell.Min {
			val = *cell.Min
		}
		if cell.Max != nil && val > *cell.Max {
			val = *cell.Max
		}
		return val
	case "boolean":
		return sampleIndex%2 == 1
	case "date":
		return fmt.Sprintf("2026-01-%02d", 14+sampleIndex)
	case "datetime":
		return fmt.Sprintf("2026-01-%02dT10:00", 14+sampleIndex)
	case "select":
		if len(cell.Options) == 0 {
			return ""
		}
		return cell.Options[(sampleIndex-1)%len(cell.Options)]
	case "multi_select":
		if len(cell.Options) == 0 {
			return []any{}
		}
		return []any{cell.Options[(sampleIndex-1)%len(cell.Options)]}
	default:
		return exampleCellValue(cell, sampleIndex)
	}
}

// importTemplate downloads an empty or example-populated CSV/XLSX template
// derived dynamically from the content type's schema.
//
//	GET /api/v1/admin/content/{type}/_template?format=csv|xlsx&examples=1
func (a AdminAPI) importTemplate(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "xlsx" {
		api.WriteError(w, r, http.StatusBadRequest, "format must be csv or xlsx", nil)
		return
	}
	includeExamples, err := parseBoolQuery(r.URL.Query().Get("examples"), r.URL.Query().Get("sample"))
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	readable := func(field Field) bool {
		return a.fieldReadable(r, field)
	}
	if format == "xlsx" {
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="`+definition.ID+`-template.xlsx"`)
	} else {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+definition.ID+`-template.csv"`)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if err := WriteImportTemplate(w, definition, format, includeExamples, readable); err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "could not generate template", nil)
	}
}

func parseBoolQuery(values ...string) (bool, error) {
	for _, raw := range values {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" {
			continue
		}
		switch v {
		case "1", "true", "yes":
			return true, nil
		case "0", "false", "no":
			return false, nil
		default:
			return false, errors.New("examples must be a boolean (1, 0, true, false)")
		}
	}
	return false, nil
}
