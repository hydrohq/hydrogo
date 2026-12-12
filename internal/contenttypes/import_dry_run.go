package contenttypes

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/richtext"
)

// ImportIssue describes a row- and field-level validation error or warning
// produced during dry-run import simulation.
type ImportIssue struct {
	Row      int    `json:"row"`
	Line     int    `json:"line"`
	Field    string `json:"field,omitempty"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// ImportDryRunReport summarizes a schema-driven dry-run validation without
// writing any records to storage.
type ImportDryRunReport struct {
	DryRun      bool          `json:"dry_run"`
	Valid       bool          `json:"valid"`
	Rows        int           `json:"rows"`
	ValidRows   int           `json:"valid_rows"`
	InvalidRows int           `json:"invalid_rows"`
	Created     int           `json:"created"`
	Errors      []ImportIssue `json:"errors"`
	Warnings    []ImportIssue `json:"warnings"`
	DryRunToken string        `json:"dry_run_token,omitempty"`
	PayloadHash string        `json:"payload_hash,omitempty"`
	ExpiresAt   string        `json:"expires_at,omitempty"`
}

func (a AdminAPI) simulateImport(r *http.Request, definition Definition, schema collections.Schema, rows [][]string, columns []Field) (ImportDryRunReport, []map[string]any) {
	report := ImportDryRunReport{
		DryRun:   true,
		Rows:     len(rows),
		Created:  0,
		Errors:   []ImportIssue{},
		Warnings: []ImportIssue{},
	}
	payloads := make([]map[string]any, 0, len(rows))
	seenUnique := make(map[string]map[string]int)
	for _, sf := range schema.Fields {
		if sf.Unique {
			seenUnique[sf.ID] = make(map[string]int)
		}
	}

	var hookRequest *http.Request
	var cancelHooks func()
	if len(definition.Hooks) > 0 {
		hookRequest, cancelHooks = a.hookBudget(r)
		defer cancelHooks()
	}

	invalidRowSet := make(map[int]bool)
	recordError := func(rowIndex int, fieldID, code, message string) {
		invalidRowSet[rowIndex] = true
		report.Errors = append(report.Errors, ImportIssue{
			Row:      rowIndex + 1,
			Line:     rowIndex + 2,
			Field:    fieldID,
			Code:     code,
			Severity: "error",
			Message:  message,
		})
	}
	recordWarning := func(rowIndex int, fieldID, code, message string) {
		report.Warnings = append(report.Warnings, ImportIssue{
			Row:      rowIndex + 1,
			Line:     rowIndex + 2,
			Field:    fieldID,
			Code:     code,
			Severity: "warning",
			Message:  message,
		})
	}

	for rowIndex, row := range rows {
		payload := make(map[string]any, len(columns))
		rowHasError := false
		nonEmptyCells := 0

		for pos, field := range columns {
			rawCell := row[pos]
			trimmed := strings.TrimSpace(rawCell)
			if trimmed != "" {
				nonEmptyCells++
			}
			if rawCell != trimmed && trimmed != "" {
				recordWarning(rowIndex, field.ID, "whitespace_trimmed", fmt.Sprintf("leading or trailing whitespace trimmed on %q", field.ID))
			}
			value, present, err := csvValue(field, rawCell)
			if err != nil {
				rowHasError = true
				recordError(rowIndex, field.ID, "invalid", fmt.Sprintf("invalid %s value for %q", field.Kind, field.ID))
				continue
			}
			if present {
				payload[field.ID] = value
				if text, isStr := value.(string); isStr {
					if field.Kind == "richtext" && richtext.Clean(text) != text {
						recordWarning(rowIndex, field.ID, "sanitized", fmt.Sprintf("rich text in %q will be sanitized on save", field.ID))
					}
					if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) && field.Kind != "number" {
						recordWarning(rowIndex, field.ID, "formula_prefix", fmt.Sprintf("value in %q starts with a spreadsheet formula prefix", field.ID))
					}
				}
			}
		}

		if nonEmptyCells == 0 {
			recordWarning(rowIndex, "", "empty_row", "row contains no values")
		}

		for _, sf := range schema.Fields {
			if sf.Sequence != nil || sf.Computed != "" || sf.Rollup != nil || (schema.States != nil && schema.States.Field == sf.ID) {
				continue
			}
			val, present := payload[sf.ID]
			if !present || val == nil || val == "" {
				if sf.Required {
					// Avoid duplicate error if csvValue already failed on this field.
					if !hasFieldError(report.Errors, rowIndex+1, sf.ID) {
						rowHasError = true
						recordError(rowIndex, sf.ID, "required", fmt.Sprintf("field %q is required", sf.ID))
					}
				}
				continue
			}
			if sf.Kind == collections.DateTime {
				if text, ok := val.(string); ok {
					parsed, okDate := parseImportDateTime(text)
					if !okDate {
						rowHasError = true
						recordError(rowIndex, sf.ID, "invalid", fmt.Sprintf("invalid date/datetime value for %q", sf.ID))
						continue
					}
					val = parsed
				}
			}
			if err := collections.ValidateFieldValue(sf, val); err != nil {
				rowHasError = true
				recordError(rowIndex, sf.ID, "invalid", fmt.Sprintf("invalid value for %q", sf.ID))
			}
		}

		if !rowHasError {
			if err := a.scopePayload(r, definition, "", payload); err != nil {
				rowHasError = true
				recordError(rowIndex, "", "forbidden", "row violates ownership scope")
			} else if err := a.guardPeriod(r, definition, "", payload); err != nil {
				rowHasError = true
				recordError(rowIndex, "", "period_locked", "target period is closed")
			}
		}

		storagePayload := toStorage(schema, payload)
		if !rowHasError {
			if _, err := a.Service.DryRunCreate(r.Context(), definition.ID, storagePayload); err != nil {
				rowHasError = true
				status, message, fields := serviceFailure(err, schema)
				_ = status
				if len(fields) == 0 {
					recordError(rowIndex, "", "invalid", message)
				} else {
					for fieldID, code := range fields {
						recordError(rowIndex, fieldID, code, message)
					}
				}
			}
		}

		// Check unique constraints both within the file and against stored records.
		for fieldID, seen := range seenUnique {
			val, present := storagePayload[fieldID]
			if !present || val == nil || val == "" {
				continue
			}
			key := fmt.Sprint(val)
			if firstRow, dup := seen[key]; dup {
				rowHasError = true
				recordError(rowIndex, fieldID, "duplicate_in_file", fmt.Sprintf("duplicate value for unique field %q (first seen at row %d)", fieldID, firstRow))
				continue
			}
			seen[key] = rowIndex + 1

			existing, qErr := a.Service.QueryRecords(r.Context(), definition.ID, collections.Query{
				Limit: 1,
				Where: []collections.Condition{{Field: fieldID, Op: collections.Equals, Value: key}},
			})
			if qErr == nil && len(existing) > 0 {
				rowHasError = true
				recordError(rowIndex, fieldID, "taken", fmt.Sprintf("value for unique field %q already exists", fieldID))
			}
		}

		if !rowHasError && len(definition.Hooks) > 0 {
			if err := a.runHooks(hookRequest, definition, HookEvent{On: "create", Fields: storagePayload}); err != nil {
				rowHasError = true
				_, message, _ := serviceFailure(err, schema)
				recordError(rowIndex, "", "hook_rejected", message)
			}
		}

		if !rowHasError {
			payloads = append(payloads, payload)
		}
	}

	report.InvalidRows = len(invalidRowSet)
	report.ValidRows = report.Rows - report.InvalidRows
	report.Valid = len(report.Errors) == 0
	return report, payloads
}

func hasFieldError(issues []ImportIssue, row int, fieldID string) bool {
	for _, issue := range issues {
		if issue.Row == row && issue.Field == fieldID {
			return true
		}
	}
	return false
}

func parseImportDateTime(text string) (string, bool) {
	for _, layout := range storageDateLayouts {
		if parsed, err := time.Parse(layout, text); err == nil {
			return parsed.UTC().Format(time.RFC3339), true
		}
	}
	return "", false
}
