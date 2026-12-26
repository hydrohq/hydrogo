package contenttypes

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/xlsx"
)

// CSV transfer limits.
const (
	MaxExportRecords = 50000
	MaxImportRows    = 1000
	maxImportBytes   = 5 << 20
)

// exportColumns are the fields written to CSV: everything the caller may
// read. Values of one record are joined with ";" for lists.
func (a AdminAPI) exportColumns(r *http.Request, definition Definition) []Field {
	var columns []Field
	for _, field := range definition.Fields {
		if a.fieldReadable(r, field) {
			columns = append(columns, field)
		}
	}
	return columns
}

// export streams the records matching the list filters as CSV: a header of
// field ids, then one row per record (columns id, then the fields). Row
// access and field permissions apply. Cells that a spreadsheet would run as
// a formula are prefixed with an apostrophe.
//
//	GET /api/v1/admin/content/deals/_export?filter[stage]=won
func (a AdminAPI) export(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	query, ok := a.scopedQuery(w, r, definition)
	if !ok {
		return
	}
	columns := a.exportColumns(r, definition)
	header := make([]string, 0, len(columns)+1)
	header = append(header, "id")
	for _, field := range columns {
		header = append(header, field.ID)
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+definition.ID+`.csv"`)
	w.Header().Set("Cache-Control", "private, no-store")
	out := csv.NewWriter(w)
	_ = out.Write(header)
	err := a.eachRecord(r, definition.ID, query, MaxExportRecords, func(record collections.Record) error {
		item := a.present(r, definition.ID, Flatten(record))
		row := make([]string, 0, len(header))
		row = append(row, record.ID)
		for _, field := range columns {
			row = append(row, csvCell(item[field.ID]))
		}
		return out.Write(row)
	})
	if err != nil {
		// The status line is already out; end the file with a marker row
		// so a truncated export cannot pass for a complete one.
		_ = out.Write([]string{"# export incomplete: " + exportFailure(err)})
	}
	out.Flush()
}

func exportFailure(err error) string {
	if errors.Is(err, errTooMany) {
		return fmt.Sprintf("more than %d records; narrow the filters", MaxExportRecords)
	}
	return "storage error"
}

// csvCell renders a value for CSV and defuses spreadsheet formulas.
func csvCell(value any) string {
	var text string
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		text = typed
	case bool:
		text = strconv.FormatBool(typed)
	case float64:
		text = strconv.FormatFloat(typed, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, part := range typed {
			parts = append(parts, csvCell(part))
		}
		text = strings.Join(parts, ";")
	default:
		text = fmt.Sprint(typed)
	}
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		if _, err := strconv.ParseFloat(text, 64); err != nil {
			return "'" + text
		}
	}
	return text
}

// importCSV creates one record per CSV/XLSX row, all in one transaction: the
// first failing row rolls everything back and is named as rows[i].<field>.
// The first row names the columns (field ids; "id" is not accepted). Add
// ?dry_run=1 to validate without saving and receive a dry_run_token. Needs
// write access to the type and, with row access, the rows become the caller's.
//
//	POST /api/v1/admin/content/deals/_import   (Content-Type: text/csv or xlsx)
func (a AdminAPI) importCSV(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	dryRun := r.URL.Query().Get("dry_run") == "1" || strings.EqualFold(r.URL.Query().Get("dry_run"), "true")
	r = a.withActor(r)
	schema, err := a.Service.GetSchema(r.Context(), definition.ID)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}

	dryRunToken := strings.TrimSpace(r.Header.Get("X-Dry-Run-Token"))
	if dryRunToken == "" {
		dryRunToken = strings.TrimSpace(r.URL.Query().Get("dry_run_token"))
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))

	if !dryRun && dryRunToken != "" && r.ContentLength == 0 {
		a.commitWithToken(w, r, definition, schema, dryRunToken, "")
		return
	}

	rows, columns, err := a.readImport(r, w, definition)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	if dryRun {
		report, payloads := a.simulateImport(r, definition, schema, rows, columns)
		if report.Valid && a.ImportStore != nil {
			payloadHash := computeImportHash(definition.ID, columns, rows)
			token, expiresAt := a.ImportStore.registerDryRun(r.Context(), definition.ID, payloadHash, payloads)
			report.DryRunToken = token
			report.PayloadHash = payloadHash
			report.ExpiresAt = expiresAt.Format(time.RFC3339)
		}
		api.WriteData(w, http.StatusOK, report, nil)
		return
	}

	payloadHash := computeImportHash(definition.ID, columns, rows)
	var lease *commitLease
	if a.ImportStore != nil {
		switch {
		case dryRunToken != "":
			lease, err = a.ImportStore.acquireCommit(r.Context(), definition.ID, "token", dryRunToken, payloadHash)
		case idempotencyKey != "":
			lease, err = a.ImportStore.acquireCommit(r.Context(), definition.ID, "idem", idempotencyKey, payloadHash)
		}
		if err != nil {
			a.writeIdempotencyError(w, r, err)
			return
		}
		if lease != nil && lease.replay {
			api.WriteData(w, lease.status, lease.body, nil)
			return
		}
	}

	// Convert every row and consult the hooks before the transaction opens, so
	// no hook call runs while the database holds locks.
	payloads := make([]map[string]any, 0, len(rows))
	for index, row := range rows {
		payload := make(map[string]any, len(columns))
		for position, field := range columns {
			value, present, convErr := csvValue(field, row[position])
			if convErr != nil {
				lease.finish(0, nil, false)
				a.writeImportFailure(w, r, &batchError{index: index, err: convErr, schema: schema})
				return
			}
			if present {
				payload[field.ID] = value
			}
		}
		payloads = append(payloads, payload)
	}
	a.executeImportCommit(w, r, definition, schema, payloads, lease)
}

// commitImport commits a previously validated dry-run import idempotently.
//
//	POST /api/v1/admin/content/{type}/_import/commit
func (a AdminAPI) commitImport(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	token := strings.TrimSpace(r.Header.Get("X-Dry-Run-Token"))
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("dry_run_token"))
	}
	if token == "" && r.ContentLength != 0 {
		var body struct {
			DryRunToken string `json:"dry_run_token"`
		}
		if !api.DecodeJSON(w, r, &body, api.DefaultMaxBodyBytes) {
			return
		}
		token = strings.TrimSpace(body.DryRunToken)
	}
	if token == "" {
		api.WriteError(w, r, http.StatusBadRequest, "dry_run_token is required", nil)
		return
	}
	r = a.withActor(r)
	schema, err := a.Service.GetSchema(r.Context(), definition.ID)
	if err != nil {
		writeServiceError(w, r, err, schema)
		return
	}
	a.commitWithToken(w, r, definition, schema, token, "")
}

func (a AdminAPI) commitWithToken(w http.ResponseWriter, r *http.Request, definition Definition, schema collections.Schema, token, payloadHash string) {
	if a.ImportStore == nil {
		api.WriteError(w, r, http.StatusNotFound, errInvalidDryRunToken.Error(), nil)
		return
	}
	lease, err := a.ImportStore.acquireCommit(r.Context(), definition.ID, "token", token, payloadHash)
	if err != nil {
		a.writeIdempotencyError(w, r, err)
		return
	}
	if lease.replay {
		api.WriteData(w, lease.status, lease.body, nil)
		return
	}
	a.executeImportCommit(w, r, definition, schema, lease.payloads, lease)
}

func (a AdminAPI) writeIdempotencyError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errInvalidDryRunToken):
		api.WriteError(w, r, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, errIdempotencyConflict):
		api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
	default:
		api.WriteError(w, r, http.StatusRequestTimeout, "import request cancelled", nil)
	}
}

func (a AdminAPI) executeImportCommit(w http.ResponseWriter, r *http.Request, definition Definition, schema collections.Schema, payloads []map[string]any, lease *commitLease) {
	if len(definition.Hooks) > 0 {
		hookRequest, cancel := a.hookBudget(r)
		defer cancel()
		for index, payload := range payloads {
			if err := a.runHooks(hookRequest, definition, HookEvent{On: "create", Fields: toStorage(schema, payload)}); err != nil {
				lease.finish(0, nil, false)
				a.writeImportFailure(w, r, &batchError{index: index, err: err, schema: schema})
				return
			}
		}
	}
	var created []string
	err := a.Service.InTransaction(r.Context(), func(tx collections.Service) error {
		inTx := a
		inTx.hooksDone = true
		inTx.Service = tx
		inTx.Audit = nil
		for index, payload := range payloads {
			record, err := inTx.save(r, schema, "", payload)
			if err != nil {
				return &batchError{index: index, err: err, schema: schema}
			}
			id, _ := record["id"].(string)
			created = append(created, id)
		}
		return nil
	})
	var failed *batchError
	switch {
	case err == nil:
		if a.Audit != nil {
			afterJSON, _ := json.Marshal(map[string]any{"rows": len(payloads), "created": len(created)})
			_ = a.Audit.RecordDetails(r.Context(), "content.import", definition.ID, nil, afterJSON)
		}
		resp := map[string]any{
			"rows":              len(payloads),
			"created":           len(created),
			"dry_run":           false,
			"idempotent_replay": false,
		}
		lease.finish(http.StatusOK, resp, true)
		api.WriteData(w, http.StatusOK, resp, nil)
	case errors.As(err, &failed):
		lease.finish(0, nil, false)
		a.writeImportFailure(w, r, failed)
	case errors.Is(err, collections.ErrNoTransactions):
		lease.finish(0, nil, false)
		api.WriteError(w, r, http.StatusNotImplemented, "import is not available with this storage", nil)
	default:
		lease.finish(0, nil, false)
		writeServiceError(w, r, err, collections.Schema{})
	}
}

// writeImportFailure answers the first failing row as rows[i].<field>.
func (a AdminAPI) writeImportFailure(w http.ResponseWriter, r *http.Request, failed *batchError) {
	status, message, fields := serviceFailure(failed.err, failed.schema)
	prefixed := map[string]string{}
	for field, code := range fields {
		prefixed[fmt.Sprintf("rows[%d].%s", failed.index, field)] = code
	}
	if len(prefixed) == 0 {
		prefixed[fmt.Sprintf("rows[%d]", failed.index)] = message
	}
	api.WriteError(w, r, status, fmt.Sprintf("row %d failed: %s", failed.index+1, message), prefixed)
}

// readImport parses a CSV or XLSX body into rows aligned with the returned columns.
func (a AdminAPI) readImport(r *http.Request, w http.ResponseWriter, definition Definition) ([][]string, []Field, error) {
	allRows, err := a.readImportGrid(r, w)
	if err != nil {
		return nil, nil, err
	}
	if len(allRows) == 0 {
		return nil, nil, errors.New("the import file needs a header row of field ids")
	}
	header := allRows[0]
	columns := make([]Field, 0, len(header))
	seen := map[string]bool{}
	for _, name := range header {
		name = strings.TrimSpace(strings.TrimPrefix(name, "\ufeff"))
		field, found := fieldByID(definition, name)
		switch {
		case !found || !isImportableField(definition, field) || !a.fieldReadable(r, field) || !a.fieldWritable(r, field):
			return nil, nil, fmt.Errorf("column %q is not a field that can be imported", name)
		case seen[name]:
			return nil, nil, fmt.Errorf("column %q appears twice", name)
		}
		seen[name] = true
		columns = append(columns, field)
	}
	rows := allRows[1:]
	if len(rows) > MaxImportRows {
		return nil, nil, fmt.Errorf("at most %d rows per import", MaxImportRows)
	}
	if len(rows) == 0 {
		return nil, nil, errors.New("the import file has no rows")
	}
	for index, row := range rows {
		if len(row) != len(columns) {
			return nil, nil, fmt.Errorf("row %d has %d cells, the header has %d", index+1, len(row), len(columns))
		}
	}
	return rows, columns, nil
}

func (a AdminAPI) readImportGrid(r *http.Request, w http.ResponseWriter) ([][]string, error) {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))

	if strings.HasPrefix(contentType, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)
		if err := r.ParseMultipartForm(maxImportBytes); err != nil { // #nosec G120 -- body bounded by http.MaxBytesReader above
			return nil, errors.New("the import file could not be read (too large or malformed)")
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			return nil, errors.New("missing multipart file field")
		}
		defer file.Close()
		ext := strings.ToLower(filepath.Ext(header.Filename))
		if ext == ".xlsx" || format == "xlsx" {
			rows, err := xlsx.Read(file, maxImportBytes, MaxImportRows)
			if err != nil {
				return nil, errors.New("the XLSX could not be read (too large or malformed)")
			}
			return rows, nil
		}
		return readCSVGrid(file)
	}

	limited := http.MaxBytesReader(w, r.Body, maxImportBytes)
	if format == "xlsx" || strings.Contains(contentType, "spreadsheetml.sheet") {
		rows, err := xlsx.Read(limited, maxImportBytes, MaxImportRows)
		if err != nil {
			return nil, errors.New("the XLSX could not be read (too large or malformed)")
		}
		return rows, nil
	}
	return readCSVGrid(limited)
}

func readCSVGrid(src io.Reader) ([][]string, error) {
	reader := csv.NewReader(src)
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, errors.New("the CSV needs a header row of field ids")
	}
	rows := [][]string{header}
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("the CSV could not be read (too large or malformed)")
		}
		if len(rows) > MaxImportRows {
			return nil, fmt.Errorf("at most %d rows per import", MaxImportRows)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// csvValue converts a cell to the field's value; empty cells are left out.
func csvValue(field Field, cell string) (any, bool, error) {
	cell = strings.TrimSpace(cell)
	if cell == "" {
		return nil, false, nil
	}
	invalid := func() (any, bool, error) {
		return nil, false, &saveError{err: fmt.Errorf("%w: %s", collections.ErrInvalidRecord, field.ID), data: map[string]any{field.ID: cell}}
	}
	switch field.Kind {
	case "number":
		number, err := strconv.ParseFloat(cell, 64)
		if err != nil {
			return invalid()
		}
		return number, true, nil
	case "boolean":
		switch strings.ToLower(cell) {
		case "true", "1", "yes":
			return true, true, nil
		case "false", "0", "no":
			return false, true, nil
		}
		return invalid()
	case "select", "multi_select":
		if field.Kind == "multi_select" || field.Many {
			var items []any
			for _, item := range strings.Split(cell, ";") {
				if item = strings.TrimSpace(item); item != "" {
					items = append(items, item)
				}
			}
			return items, true, nil
		}
	case "relation":
		if field.Many {
			var ids []any
			for _, id := range strings.Split(cell, ";") {
				if id = strings.TrimSpace(id); id != "" {
					ids = append(ids, id)
				}
			}
			return ids, true, nil
		}
	case "lines":
		var rows []map[string]any
		if err := json.Unmarshal([]byte(cell), &rows); err != nil || rows == nil {
			return invalid()
		}
		return rows, true, nil
	}
	return cell, true, nil
}
