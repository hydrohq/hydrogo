package contenttypes

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/printdoc"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

var (
	defaultPrintOnce   sync.Once
	defaultPrintEngine *printdoc.Engine
	defaultPrintErr    error
)

func (a AdminAPI) printEngine() (*printdoc.Engine, error) {
	if a.Print != nil {
		return a.Print, nil
	}
	defaultPrintOnce.Do(func() {
		defaultPrintEngine, defaultPrintErr = printdoc.NewEngine()
	})
	return defaultPrintEngine, defaultPrintErr
}

func (a AdminAPI) pdfConverterActive() bool {
	if a.PDFConverter == nil {
		return false
	}
	if sc, ok := a.PDFConverter.(*printdoc.SidecarClient); ok {
		return sc.Enabled()
	}
	return true
}

func (a AdminAPI) printTemplates(w http.ResponseWriter, r *http.Request) {
	if !a.canListPrintTemplates(r) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	engine, err := a.printEngine()
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "print engine unavailable", nil)
		return
	}
	api.WriteData(w, http.StatusOK, map[string]any{
		"templates":   engine.List(),
		"profiles":    printdoc.ValidProfiles(),
		"pdf_enabled": a.pdfConverterActive(),
	}, nil)
}

func (a AdminAPI) canListPrintTemplates(r *http.Request) bool {
	if a.Authorize != nil && a.Authorize(r, false) {
		return true
	}
	if a.Can == nil {
		return false
	}
	for _, def := range a.types() {
		if perm := def.Permissions.For(false); perm != "" && a.Can(r, perm) {
			return true
		}
	}
	return false
}

func (a AdminAPI) printRecord(w http.ResponseWriter, r *http.Request) {
	definition, collection, ok := a.resolve(w, r, false)
	if !ok {
		return
	}

	templateName := r.PathValue("template")
	if templateName == "" {
		templateName = strings.TrimSpace(r.URL.Query().Get("template"))
	}
	if templateName == "" {
		templateName = printdoc.DefaultTemplate
	}
	if err := printdoc.ValidateTemplateName(templateName); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid print template", nil)
		return
	}

	profile, err := printdoc.ParseProfile(r.URL.Query().Get("profile"), "")
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid print profile", nil)
		return
	}
	if strings.TrimSpace(r.URL.Query().Get("profile")) == "" {
		profile = ""
	}

	locale, translate, ok := a.listLocale(r.URL.Query(), definition)
	if !ok {
		api.WriteError(w, r, http.StatusBadRequest, "unsupported locale", nil)
		return
	}

	id := r.PathValue("id")
	expand, err := a.expansion(r).parse(r.URL.Query(), definition)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}

	record, err := a.Service.GetRecord(r.Context(), definition.ID, id)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}

	item := a.present(r, definition.ID, Flatten(record))
	expanded, err := a.expansion(r).load(r.Context(), expand, []collections.Record{record})
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	// Print shows relation labels instead of raw record IDs. Resolve every
	// readable relation field, not only when the caller remembered ?expand=.
	relationFields := make([]Field, 0)
	for _, field := range definition.Fields {
		if (field.Kind == "relation" || (field.Kind == "text" && field.Widget == "relation")) && !field.Private {
			relationFields = append(relationFields, field)
		}
	}
	if len(relationFields) > 0 {
		resolved, relErr := a.expansion(r).load(r.Context(), relationFields, []collections.Record{record})
		if relErr == nil {
			if expanded == nil {
				expanded = map[string]map[string]any{}
			}
			if expanded[record.ID] == nil {
				expanded[record.ID] = map[string]any{}
			}
			for key, value := range resolved[record.ID] {
				if _, exists := expanded[record.ID][key]; !exists {
					expanded[record.ID][key] = value
				}
			}
		}
	}
	if related, ok := expanded[record.ID]; ok {
		item["expanded"] = related
	}
	if translate {
		translations, err := a.ListLocalized(r, collection, []string{id}, locale)
		if err != nil {
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
		if translation, ok := translations[id]; ok {
			item = withFallback(item, translation)
		}
	}

	engine, err := a.printEngine()
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "print engine unavailable", nil)
		return
	}

	tenantLabel := ""
	if scope, err := tenant.FromContext(r.Context()); err == nil {
		tenantLabel = scope.Slug
		if tenantLabel == "" {
			tenantLabel = scope.TenantID
		}
	}

	docData := buildDocumentData(definition, id, locale, tenantLabel, item, expanded[record.ID])
	rendered, meta, err := engine.Render(r.Context(), templateName, profile, docData)
	if err != nil {
		if errors.Is(err, printdoc.ErrTemplateNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "print template not found", nil)
			return
		}
		if errors.Is(err, printdoc.ErrInvalidTemplateName) {
			api.WriteError(w, r, http.StatusBadRequest, "invalid print template", nil)
			return
		}
		api.WriteError(w, r, http.StatusInternalServerError, "failed to render print document", nil)
		return
	}

	effectiveProfile := meta.DefaultProfile
	if profile != "" {
		effectiveProfile = profile
	}

	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("format")), "pdf") {
		if !a.pdfConverterActive() {
			api.WriteError(w, r, http.StatusNotImplemented, "pdf sidecar is not enabled", nil)
			return
		}
		pdfBytes, err := a.PDFConverter.Convert(r.Context(), printdoc.PDFRequest{
			HTML:     string(rendered),
			Profile:  effectiveProfile,
			Template: meta.Name,
			Title:    docData.Title,
		})
		if err != nil {
			if errors.Is(err, printdoc.ErrSidecarDisabled) {
				api.WriteError(w, r, http.StatusNotImplemented, "pdf sidecar is not enabled", nil)
				return
			}
			api.WriteError(w, r, http.StatusBadGateway, "pdf sidecar conversion failed", nil)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s-%s.pdf"`, sanitizeFilenameToken(definition.ID), sanitizeFilenameToken(id)))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pdfBytes)
		return
	}

	writePrintHTMLHeaders(w, rendered)
	w.WriteHeader(http.StatusOK)
	// #nosec G705 -- rendered by html/template and served with script-src 'none' CSP
	_, _ = w.Write(rendered)
}

func writePrintHTMLHeaders(w http.ResponseWriter, rendered []byte) {
	_, styleHashes := security.InlineCSPHashes(rendered)
	styleSrc := "'self'"
	for _, hash := range styleHashes {
		styleSrc += " 'sha256-" + hash + "'"
	}
	csp := "default-src 'none'; script-src 'none'; style-src " + styleSrc + "; img-src 'self' data:; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", csp)
}

func buildDocumentData(def Definition, recordID, locale, tenantID string, item map[string]any, related map[string]any) printdoc.DocumentData {
	title := recordTitleFromItem(def, item)
	if title == "" {
		title = def.Label
	}
	if title == "" {
		title = def.ID
	}
	collectionLabel := def.Label
	if collectionLabel == "" {
		collectionLabel = def.ID
	}
	fields := make([]printdoc.FieldEntry, 0, len(def.Fields))
	var linesField *Field
	for index := range def.Fields {
		f := def.Fields[index]
		if f.Kind == "lines" {
			if linesField == nil {
				linesField = &def.Fields[index]
			}
			continue
		}
		val, exists := item[f.ID]
		if !exists {
			continue
		}
		label := f.Label
		if label == "" {
			label = f.ID
		}
		fields = append(fields, printdoc.FieldEntry{
			ID:    f.ID,
			Label: label,
			Value: printFieldValue(f, val, related),
			Kind:  string(f.Kind),
		})
	}
	var items []any
	columns := []printdoc.ItemColumn{}
	if linesField != nil {
		if raw, ok := item[linesField.ID]; ok {
			if rows, okRows := lineRows(raw); okRows && len(rows) > 0 {
				items = rowsValue(rows)
				for _, cell := range linesField.Fields {
					label := cell.Label
					if label == "" {
						label = cell.ID
					}
					columns = append(columns, printdoc.ItemColumn{ID: cell.ID, Label: label})
				}
			}
		}
	}
	if items == nil {
		for _, key := range []string{"items", "lines", "line_items"} {
			if raw, ok := item[key]; ok {
				if slice, isSlice := raw.([]any); isSlice && len(slice) > 0 {
					items = slice
					break
				}
			}
		}
	}
	var rows [][]string
	if len(items) > 0 && len(columns) > 0 {
		for _, rawRow := range items {
			rowMap, _ := rawRow.(map[string]any)
			row := make([]string, 0, len(columns))
			for _, column := range columns {
				value := rowMap[column.ID]
				if cell, ok := lineCellByID(*linesField, column.ID); ok {
					row = append(row, printFieldValue(cell, value, nil))
				} else {
					row = append(row, printdoc.FormatValue(value))
				}
			}
			rows = append(rows, row)
		}
	}
	return printdoc.DocumentData{
		Title:           title,
		Collection:      def.ID,
		CollectionLabel: collectionLabel,
		RecordID:        recordID,
		Locale:          locale,
		PrintedAt:       time.Now().UTC().Format("2006-01-02 15:04 UTC"),
		Tenant:          tenantID,
		Fields:          fields,
		Record:          item,
		Items:           items,
		ItemColumns:     columns,
		ItemRows:        rows,
	}
}

// recordTitleFromItem picks the human label of a record: its declared title
// field, then the common title-ish fields, never the internal record ID.
func recordTitleFromItem(def Definition, item map[string]any) string {
	if key := strings.TrimSpace(def.TitleField); key != "" {
		if text := printScalarText(item[key]); text != "" {
			return text
		}
	}
	for _, key := range []string{"title", "name", "number", "code", "subject", "label", "slug", "email"} {
		if text := printScalarText(item[key]); text != "" {
			return text
		}
	}
	return ""
}

func printScalarText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case float64, bool, int, int64:
		return fmt.Sprint(typed)
	default:
		return ""
	}
}

func printRelatedTitle(item map[string]any) string {
	if item == nil {
		return ""
	}
	for _, key := range []string{"title", "name", "number", "code", "subject", "label", "sku", "email", "slug"} {
		if text := printScalarText(item[key]); text != "" {
			return text
		}
	}
	if id := printScalarText(item["id"]); id != "" {
		return id
	}
	return ""
}

// printFieldValue renders one field for a printed document: relation IDs become
// readable labels, datetimes become readable UTC dates, lists are joined.
func printFieldValue(field Field, value any, related map[string]any) string {
	if field.Kind == "relation" || field.Widget == "relation" {
		if related != nil {
			if raw, ok := related[field.ID]; ok {
				switch typed := raw.(type) {
				case map[string]any:
					if title := printRelatedTitle(typed); title != "" {
						return title
					}
				case []any:
					labels := make([]string, 0, len(typed))
					for _, entry := range typed {
						if row, okRow := entry.(map[string]any); okRow {
							if title := printRelatedTitle(row); title != "" {
								labels = append(labels, title)
							}
						}
					}
					if len(labels) > 0 {
						return strings.Join(labels, ", ")
					}
				case []map[string]any:
					labels := make([]string, 0, len(typed))
					for _, row := range typed {
						if title := printRelatedTitle(row); title != "" {
							labels = append(labels, title)
						}
					}
					if len(labels) > 0 {
						return strings.Join(labels, ", ")
					}
				}
			}
		}
		return printdoc.FormatValue(value)
	}
	switch field.Kind {
	case "datetime":
		if text, ok := value.(string); ok {
			return formatPrintDateTime(text)
		}
	case "date":
		if text, ok := value.(string); ok {
			for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} {
				if parsed, err := time.Parse(layout, text); err == nil {
					return parsed.UTC().Format("2006-01-02")
				}
			}
			return text
		}
	}
	return printdoc.FormatValue(value)
}

func formatPrintDateTime(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "—"
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			parsed = parsed.UTC()
			if parsed.Second() != 0 || parsed.Nanosecond() != 0 {
				return parsed.Format("2006-01-02 15:04:05 UTC")
			}
			return parsed.Format("2006-01-02 15:04 UTC")
		}
	}
	return trimmed
}

func sanitizeFilenameToken(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "document"
	}
	return b.String()
}
