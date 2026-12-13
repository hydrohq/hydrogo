package contenttypes

import (
	"encoding/csv"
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
	if field.Kind == "lines" || field.Computed != "" || field.Sequence != nil || field.Rollup != nil {
		// A lines field is a nested row set, which a flat CSV/XLSX cell cannot
		// carry.
		return false
	}
	if definition.States != nil && definition.States.Field == field.ID {
		return false
	}
	return true
}

func (a AdminAPI) importColumns(r *http.Request, definition Definition) []Field {
	columns := make([]Field, 0, len(definition.Fields))
	for _, field := range definition.Fields {
		if isImportableField(definition, field) && a.fieldReadable(r, field) {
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
			row = append(row, exampleCellValue(field, sampleIndex))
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
		base := strings.TrimSpace(field.Label)
		if base == "" {
			base = field.ID
		}
		return fmt.Sprintf("Example %s %d", base, sampleIndex)
	case "richtext":
		return fmt.Sprintf("Example %s %d", field.ID, sampleIndex)
	case "number":
		val := float64(sampleIndex * 10)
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
	case "select":
		if len(field.Options) == 0 {
			return ""
		}
		return field.Options[(sampleIndex-1)%len(field.Options)]
	case "media":
		return fmt.Sprintf("media_example_%d", sampleIndex)
	case "relation":
		if field.Many {
			return fmt.Sprintf("example_%d_a;example_%d_b", sampleIndex, sampleIndex)
		}
		return fmt.Sprintf("example_%d", sampleIndex)
	default:
		return fmt.Sprintf("example_%d", sampleIndex)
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
