package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/collections"
)

const invoiceLinesYAML = `id: invoices
label: Invoices
fields:
  - {id: number, label: Number, kind: text}
  - {id: total, label: Total, kind: number, decimals: 2}
  - id: lines
    label: Lines
    kind: lines
    min_rows: 1
    max_rows: 2
    total_field: line_total
    quantity_field: quantity
    unit_price_field: unit_price
    rollup_field: total
    fields:
      - {id: description, label: Description, kind: text, required: true}
      - {id: quantity, label: Quantity, kind: number}
      - {id: unit_price, label: Unit Price, kind: number, decimals: 2}
      - {id: line_total, label: Line Total, kind: number, decimals: 2}
      - {id: cost, label: Cost, kind: number, decimals: 2, write_permission: invoices.cost.write}
      - {id: note, label: Note, kind: text, read_permission: invoices.note.read}
`

const quoteLinesYAML = `id: quotes
label: Quotes
permissions:
  read: quotes.read
fields:
  - {id: title, label: Title, kind: text}
  - id: lines
    label: Lines
    kind: lines
    fields:
      - {id: description, label: Description, kind: text}
      - {id: quantity, label: Quantity, kind: number}
      - {id: unit_price, label: Unit Price, kind: number, decimals: 2}
      - {id: cost, label: Cost, kind: number, decimals: 2, write_permission: invoices.cost.write}
      - {id: note, label: Note, kind: text, read_permission: invoices.note.read}
`

func linesMux(perms ...string) func(AdminAPI) http.Handler {
	return func(api AdminAPI) http.Handler {
		api.Can = func(_ *http.Request, permission string) bool {
			for _, granted := range perms {
				if granted == permission {
					return true
				}
			}
			return false
		}
		return adminMux(api)
	}
}

func TestLinesExactTotalsAndValidationHTTP(t *testing.T) {
	service, types := newServiceFor(t, invoiceLinesYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	base := AdminAPIPath + "/invoices"

	res, body := call(t, admin, http.MethodPost, base, `{"number":"INV-1","lines":[{"description":"Tenth","quantity":3,"unit_price":0.1}]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body)
	}
	created := data(t, body)
	rows := created["lines"].([]any)
	first := rows[0].(map[string]any)
	if first["line_total"] != 0.3 || created["total"] != 0.3 {
		t.Fatalf("0.1 * 3 should be exactly 0.30: row=%v total=%v", first, created["total"])
	}

	res, body = call(t, admin, http.MethodPost, base, `{"number":"INV-2","total":999,"lines":[{"description":"Widget","quantity":2,"unit_price":19.99,"line_total":1}]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create 2: %d %s", res.Code, res.Body)
	}
	created = data(t, body)
	if created["lines"].([]any)[0].(map[string]any)["line_total"] != 39.98 {
		t.Fatalf("19.99 * 2 = %v", created["lines"])
	}
	if created["total"] != 39.98 {
		t.Fatalf("rollup should override the client value, got %v", created["total"])
	}

	// Row bounds, unknown cells and a missing required cell are 422.
	for name, payload := range map[string]string{
		"empty rows":     `{"number":"INV-3","lines":[]}`,
		"too many rows":  `{"number":"INV-3","lines":[{"description":"a"},{"description":"b"},{"description":"c"}]}`,
		"unknown cell":   `{"number":"INV-3","lines":[{"description":"a","colour":"red"}]}`,
		"missing cell":   `{"number":"INV-3","lines":[{"quantity":1}]}`,
		"bad total type": `{"number":"INV-3","lines":[{"description":"a","unit_price":"cheap"}]}`,
	} {
		res, body := call(t, admin, http.MethodPost, base, payload)
		if res.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, res.Code, res.Body)
		}
		if body["code"] != "unprocessable_entity" {
			t.Fatalf("%s body=%v", name, body)
		}
	}

	// The rollup sums the exact line totals: 0.30 + 39.98 = 40.28.
	res, body = call(t, admin, http.MethodPost, base, `{"number":"INV-4","lines":[{"description":"Tenth","quantity":3,"unit_price":0.1},{"description":"Widget","quantity":2,"unit_price":19.99}]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create 4: %d %s", res.Code, res.Body)
	}
	if got := data(t, body)["total"]; got != 40.28 {
		t.Fatalf("exact rollup = %v, want 40.28", got)
	}
}

func TestLinesRowLevelPermissionsHTTP(t *testing.T) {
	service, types := newServiceFor(t, invoiceLinesYAML)
	full := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	base := AdminAPIPath + "/invoices"

	seed := `{"number":"INV-1","lines":[{"description":"Widget","quantity":1,"unit_price":10,"cost":4,"note":"vip"},{"description":"Gadget","quantity":1,"unit_price":5,"cost":7}]}`
	res, body := call(t, full, http.MethodPost, base, seed)
	if res.Code != http.StatusCreated {
		t.Fatalf("seed: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)

	// No permissions: the readable cells stay, the read_permission cell is gone,
	// on a single read and on the list.
	noPerms := linesMux()(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	res, body = call(t, noPerms, http.MethodGet, base+"/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("get: %d %s", res.Code, res.Body)
	}
	rows := data(t, body)["lines"].([]any)
	first := rows[0].(map[string]any)
	if _, leaked := first["note"]; leaked {
		t.Fatalf("get leaked a read_permission cell: %v", first)
	}
	if first["description"] != "Widget" || first["cost"] != 4.0 || first["line_total"] != 10.0 {
		t.Fatalf("readable cells missing: %v", first)
	}
	res, body = call(t, noPerms, http.MethodGet, base, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list: %d %s", res.Code, res.Body)
	}
	for _, item := range body["data"].([]any) {
		for _, raw := range item.(map[string]any)["lines"].([]any) {
			if _, leaked := raw.(map[string]any)["note"]; leaked {
				t.Fatalf("list leaked a read_permission cell: %v", raw)
			}
		}
	}

	// A write_permission cell the caller lacks: changed value is 403...
	noCost := linesMux("invoices.note.read")(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	if res, _ := call(t, noCost, http.MethodPut, base+"/"+id, `{"number":"INV-1","lines":[{"description":"Widget","cost":99}]}`); res.Code != http.StatusForbidden {
		t.Fatalf("changed write_permission cell = %d, want 403", res.Code)
	}
	// ... a new row carrying it is 403 even when the row is otherwise new ...
	if res, _ := call(t, noCost, http.MethodPost, base, `{"number":"INV-2","lines":[{"description":"New","cost":3}]}`); res.Code != http.StatusForbidden {
		t.Fatalf("create with write_permission cell = %d, want 403", res.Code)
	}
	// ... and an omitted protected cell is preserved row by row.
	res, body = call(t, noCost, http.MethodPut, base+"/"+id, `{"number":"INV-1","lines":[{"description":"Widget","quantity":1,"unit_price":10,"note":"vip"},{"description":"Gadget","quantity":1,"unit_price":5}]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("update without protected cell: %d %s", res.Code, res.Body)
	}
	res, body = call(t, full, http.MethodGet, base+"/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("reread: %d %s", res.Code, res.Body)
	}
	rows = data(t, body)["lines"].([]any)
	if rows[0].(map[string]any)["cost"] != 4.0 || rows[1].(map[string]any)["cost"] != 7.0 {
		t.Fatalf("protected cells were not preserved by index: %v", rows)
	}

	// A value sent for a cell the caller cannot read is dropped and the stored
	// value carried over by index, so a hidden value is never overwritten.
	readOnlyNote := linesMux("invoices.cost.write")(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	res, body = call(t, readOnlyNote, http.MethodPut, base+"/"+id, `{"number":"INV-1","lines":[{"description":"Widget","note":"hijack"}]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("write of an unreadable cell = %d, want 200 (%s)", res.Code, res.Body)
	}
	if _, leaked := data(t, body)["lines"].([]any)[0].(map[string]any)["note"]; leaked {
		t.Fatalf("protected note was echoed back: %v", data(t, body))
	}
	res, body = call(t, full, http.MethodGet, base+"/"+id, "")
	if got := data(t, body)["lines"].([]any)[0].(map[string]any)["note"]; got != "vip" {
		t.Fatalf("hidden note was overwritten: %v", got)
	}

}

func TestLinesCopyFromHTTP(t *testing.T) {
	service, types := newServiceFor(t, invoiceLinesYAML, quoteLinesYAML)
	full := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	invoices := AdminAPIPath + "/invoices"
	quotes := AdminAPIPath + "/quotes"

	res, body := call(t, full, http.MethodPost, quotes, `{"title":"Q1","lines":[{"description":"Source line","quantity":4,"unit_price":2.5,"cost":8,"note":"internal"},{"description":"Second","quantity":1,"unit_price":1}]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("seed quote: %d %s", res.Code, res.Body)
	}
	sourceID := data(t, body)["id"].(string)

	// A caller who may read the source but not write the target cost copies the
	// lines: the value they may not write is dropped, never written blind.
	copier := linesMux("quotes.read", "invoices.note.read")(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	res, body = call(t, copier, http.MethodPost, invoices, `{"number":"INV-1","lines_copy_from":{"type":"quotes","id":"`+sourceID+`"}}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("copy: %d %s", res.Code, res.Body)
	}
	copied := data(t, body)
	copiedID := copied["id"].(string)
	rows := copied["lines"].([]any)
	if len(rows) != 2 {
		t.Fatalf("copied rows = %v", rows)
	}
	first := rows[0].(map[string]any)
	if first["description"] != "Source line" || first["line_total"] != 10.0 || copied["total"] != 11.0 {
		t.Fatalf("copied rows were not recalculated: %v", copied)
	}
	if _, written := first["cost"]; written {
		t.Fatalf("target write_permission cell was copied without permission: %v", first)
	}
	if first["note"] != "internal" {
		t.Fatalf("readable source cell missing: %v", first)
	}

	// A caller with every permission copies the protected cell too.
	res, body = call(t, full, http.MethodPost, invoices, `{"number":"INV-2","lines_copy_from":{"type":"quotes","id":"`+sourceID+`"}}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("full copy: %d %s", res.Code, res.Body)
	}
	if got := data(t, body)["lines"].([]any)[0].(map[string]any)["cost"]; got != 8.0 {
		t.Fatalf("authorized copy cost=%v", got)
	}

	// The copy is a snapshot: changing the source afterwards leaves the target.
	res, _ = call(t, full, http.MethodPut, quotes+"/"+sourceID, `{"title":"Q1 changed","lines":[{"description":"Changed","quantity":1,"unit_price":1}]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("update source: %d %s", res.Code, res.Body)
	}
	res, body = call(t, full, http.MethodGet, invoices+"/"+copiedID, "")
	if res.Code != http.StatusOK {
		t.Fatalf("reread target: %d %s", res.Code, res.Body)
	}
	rows = data(t, body)["lines"].([]any)
	if rows[0].(map[string]any)["description"] != "Source line" {
		t.Fatalf("target rows changed with the source: %v", rows)
	}

	// A caller who may not read the source type is refused (403).
	noSourceRead := linesMux("invoices.note.read", "invoices.cost.write")(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	if res, _ := call(t, noSourceRead, http.MethodPost, invoices, `{"number":"INV-3","lines_copy_from":{"type":"quotes","id":"`+sourceID+`"}}`); res.Code != http.StatusForbidden {
		t.Fatalf("unauthorized source read = %d, want 403", res.Code)
	}
	// An unknown source type or record is 404.
	if res, _ := call(t, full, http.MethodPost, invoices, `{"number":"INV-3","lines_copy_from":{"type":"missing","id":"x"}}`); res.Code != http.StatusNotFound {
		t.Fatalf("unknown source type = %d, want 404", res.Code)
	}
}

func TestLinesAdminMetadataAndDefinitionValidation(t *testing.T) {
	_, types := newServiceFor(t, invoiceLinesYAML)
	raw, err := json.Marshal(AdminCollections(types, false))
	if err != nil {
		t.Fatalf("marshal admin metadata: %v", err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal admin metadata: %v", err)
	}
	fields := decoded[0]["fields"].([]any)
	byID := map[string]map[string]any{}
	for _, raw := range fields {
		field := raw.(map[string]any)
		byID[field["id"].(string)] = field
	}
	if byID["lines"]["kind"] != "array" || byID["lines"]["widget"] != "lines" {
		t.Fatalf("lines metadata = %v", byID["lines"])
	}
	if byID["total"]["read_only"] != true {
		t.Fatalf("the rollup target should be read-only: %v", byID["total"])
	}

	invalid := map[string]string{
		"nested relation": `id: x
label: X
fields:
  - id: lines
    label: Lines
    kind: lines
    fields:
      - {id: owner, label: Owner, kind: relation, to: users}
`,
		"nested lines": `id: x
label: X
fields:
  - id: lines
    label: Lines
    kind: lines
    fields:
      - {id: inner, label: Inner, kind: lines, fields: [{id: a, label: A, kind: text}]}
`,
		"total with a missing quantity": `id: x
label: X
fields:
  - id: lines
    label: Lines
    kind: lines
    total_field: line_total
    unit_price_field: unit_price
    fields:
      - {id: quantity, label: Qty, kind: number}
      - {id: unit_price, label: Unit, kind: number, decimals: 2}
      - {id: line_total, label: Total, kind: number, decimals: 2}
`,
		"rollup to a text field": `id: x
label: X
fields:
  - {id: total, label: Total, kind: text}
  - id: lines
    label: Lines
    kind: lines
    rollup_field: total
    fields:
      - {id: a, label: A, kind: text}
`,
		"unknown nested key": `id: x
label: X
fields:
  - id: lines
    label: Lines
    kind: lines
    fields:
      - {id: a, label: A, kind: text, nope: 1}
`,
		"nested permission on a public type": `id: x
label: X
public: true
fields:
  - id: lines
    label: Lines
    kind: lines
    fields:
      - {id: a, label: A, kind: text, read_permission: x.a.read}
`,
	}
	for name, content := range invalid {
		if err := loadDefinitionFromYAML(t, content); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func loadDefinitionFromYAML(t *testing.T, content string) error {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadDir(dir)
	return err
}

const pricedLinesYAML = `id: orders
label: Orders
fields:
  - {id: number, label: Number, kind: text}
  - {id: total, label: Total, kind: number, decimals: 2, filterable: true}
  - id: lines
    label: Lines
    kind: lines
    total_field: line_total
    quantity_field: quantity
    unit_price_field: unit_price
    rollup_field: total
    fields:
      - {id: description, label: Description, kind: text}
      - {id: quantity, label: Quantity, kind: number}
      - {id: unit_price, label: Unit Price, kind: number, decimals: 2, read_permission: orders.price.read}
      - {id: line_total, label: Line Total, kind: number, decimals: 2}
`

// TestLinesHiddenPriceDoesNotLeakThroughTotals covers the derived values of a
// lines field: a caller who may not read the unit price must not recover it
// from the line total or the rollup.
func TestLinesHiddenPriceDoesNotLeakThroughTotals(t *testing.T) {
	service, types := newServiceFor(t, pricedLinesYAML)
	full := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	base := AdminAPIPath + "/orders"

	res, body := call(t, full, http.MethodPost, base, `{"number":"ORD-1","lines":[{"description":"Widget","quantity":3,"unit_price":10.5}]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("seed: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)
	if got := data(t, body)["total"]; got != 31.5 {
		t.Fatalf("seed rollup = %v, want 31.5", got)
	}

	noPrice := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return false }})
	res, body = call(t, noPrice, http.MethodGet, base+"/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("get: %d %s", res.Code, res.Body)
	}
	record := data(t, body)
	rows := record["lines"].([]any)
	first := rows[0].(map[string]any)
	if _, leaked := first["unit_price"]; leaked {
		t.Fatalf("get leaked unit_price: %v", first)
	}
	if _, leaked := first["line_total"]; leaked {
		t.Fatalf("get leaked the derived line_total: %v", first)
	}
	if first["description"] != "Widget" || first["quantity"] != 3.0 {
		t.Fatalf("visible cells missing: %v", first)
	}
	if _, leaked := record["total"]; leaked {
		t.Fatalf("get leaked the derived rollup: %v", record)
	}

	res, body = call(t, noPrice, http.MethodGet, base, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list: %d %s", res.Code, res.Body)
	}
	for _, item := range body["data"].([]any) {
		row := item.(map[string]any)
		if _, leaked := row["total"]; leaked {
			t.Fatalf("list leaked the derived rollup: %v", row)
		}
		for _, raw := range row["lines"].([]any) {
			cells := raw.(map[string]any)
			if _, leaked := cells["line_total"]; leaked {
				t.Fatalf("list leaked the derived line_total: %v", cells)
			}
		}
	}

	// With the permission the derived values are there as before.
	res, body = call(t, full, http.MethodGet, base+"/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("full get: %d %s", res.Code, res.Body)
	}
	first = data(t, body)["lines"].([]any)[0].(map[string]any)
	if first["unit_price"] != 10.5 || first["line_total"] != 31.5 || data(t, body)["total"] != 31.5 {
		t.Fatalf("authorized read lost the derived values: %v", data(t, body))
	}
}

// TestLinesHiddenPriceDoesNotLeakThroughAggregates covers the read paths that
// bypass a single record: an aggregate, a group_by, a filter or a sort on the
// rollup would let a caller without the unit price permission recover it from a
// visible quantity (31.5 / 3 = 10.5).
func TestLinesHiddenPriceDoesNotLeakThroughAggregates(t *testing.T) {
	service, types := newServiceFor(t, pricedLinesYAML)
	full := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	base := AdminAPIPath + "/orders"

	res, body := call(t, full, http.MethodPost, base, `{"number":"ORD-1","lines":[{"description":"Widget","quantity":3,"unit_price":10.5}]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("seed: %d %s", res.Code, res.Body)
	}
	_ = body

	noPrice := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return false }})
	for _, path := range []string{
		"/_aggregate?sum=total",
		"/_aggregate?metrics=sum:total",
		"/_aggregate?group_by=total",
		"?filter[total]=31.5",
		"?sort=total",
	} {
		res, body := call(t, noPrice, http.MethodGet, base+path, "")
		if res.Code != http.StatusBadRequest {
			t.Fatalf("%s leaked the hidden price: %d %s", path, res.Code, res.Body)
		}
		_ = body
	}

	// The authorized caller still gets the exact total.
	res, body = call(t, full, http.MethodGet, base+"/_aggregate?sum=total", "")
	if res.Code != http.StatusOK {
		t.Fatalf("authorized aggregate: %d %s", res.Code, res.Body)
	}
	if got := data(t, body)["total"].(map[string]any)["sums"].(map[string]any)["total"]; got != "31.50" {
		t.Fatalf("authorized sum = %v, want 31.50", got)
	}
}

// staleRepository serves a fixed snapshot of one record for the first read, so
// a test can act out two writers who both read the same version.
type staleRepository struct {
	collections.Repository
	stale map[string]collections.Record
}

func (s *staleRepository) GetRecord(ctx context.Context, collectionID, id string) (collections.Record, error) {
	if record, ok := s.stale[id]; ok {
		delete(s.stale, id)
		return record, nil
	}
	return s.Repository.GetRecord(ctx, collectionID, id)
}

// TestLinesCellCarryOverBindsVersion covers the lost update: a writer who
// leaves out a protected cell has it carried over from the record they read, and
// that read must be part of the CAS, so a concurrent update is a 409.
func TestLinesCellCarryOverBindsVersion(t *testing.T) {
	service, types := newServiceFor(t, invoiceLinesYAML)
	full := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	base := AdminAPIPath + "/invoices"

	res, body := call(t, full, http.MethodPost, base, `{"number":"INV-1","lines":[{"description":"Widget","quantity":1,"unit_price":10,"cost":4}]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("seed: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)
	seed, err := service.GetRecord(context.Background(), "invoices", id)
	if err != nil {
		t.Fatal(err)
	}

	// A second writer changes the protected cell after the restricted writer
	// read the record.
	res, _ = call(t, full, http.MethodPut, base+"/"+id, `{"number":"INV-1","version":1,"lines":[{"description":"Widget","quantity":1,"unit_price":10,"cost":99}]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("concurrent update: %d %s", res.Code, res.Body)
	}

	// The restricted writer never saw the new cost: their carried-over value is
	// the stale one, so the save has to fail with a conflict.
	restricted := adminMux(AdminAPI{Service: collections.Service{Repository: &staleRepository{Repository: service.Repository, stale: map[string]collections.Record{id: seed}}}, Types: types, Authorize: allowAll, Can: func(_ *http.Request, p string) bool { return p == "invoices.note.read" }})
	res, body = call(t, restricted, http.MethodPut, base+"/"+id, `{"number":"INV-1","lines":[{"description":"Widget","quantity":1,"unit_price":10}]}`)
	if res.Code != http.StatusConflict {
		t.Fatalf("stale carry-over = %d %s, want 409", res.Code, res.Body)
	}

	res, body = call(t, full, http.MethodGet, base+"/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("reread: %d %s", res.Code, res.Body)
	}
	if got := data(t, body)["lines"].([]any)[0].(map[string]any)["cost"]; got != 99.0 {
		t.Fatalf("stale protected value overwrote the newer one: %v", got)
	}
}

func TestLinesAdminCollectionMetadataAndPermissions(t *testing.T) {
	_, defs := newServiceFor(t, invoiceLinesYAML)
	cols := AdminCollections(defs, false)
	if len(cols) != 1 {
		t.Fatalf("expected 1 collection, got %d", len(cols))
	}
	var linesField, totalField *adminstudio.Field
	for i := range cols[0].Fields {
		f := &cols[0].Fields[i]
		if f.ID == "lines" {
			linesField = f
		}
		if f.ID == "total" {
			totalField = f
		}
	}
	if linesField == nil {
		t.Fatalf("missing lines field in admin collection")
	}
	if linesField.Widget != "lines" || linesField.TotalField != "line_total" || linesField.QuantityField != "quantity" || linesField.UnitPriceField != "unit_price" || linesField.RollupField != "total" {
		t.Fatalf("unexpected lines metadata: %+v", linesField)
	}
	if len(linesField.Fields) == 0 {
		t.Fatalf("expected nested fields on lines admin metadata")
	}
	if totalField == nil || !totalField.ReadOnly {
		t.Fatalf("expected parent rollup field total to be read_only, got %+v", totalField)
	}
	var lineTotalCell *adminstudio.Field
	for i := range linesField.Fields {
		if linesField.Fields[i].ID == "line_total" {
			lineTotalCell = &linesField.Fields[i]
		}
	}
	if lineTotalCell == nil || !lineTotalCell.ReadOnly {
		t.Fatalf("expected nested total_field to be read_only, got %+v", lineTotalCell)
	}

	// HideUnreadableFields drops protected nested cells when caller lacks read_permission
	// and marks cells with missing write_permission as read_only.
	filtered := HideUnreadableFields(cols, defs, func(string) bool { return false })
	for _, f := range filtered[0].Fields {
		if f.ID != "lines" {
			continue
		}
		for _, cell := range f.Fields {
			if cell.ID == "note" {
				t.Fatalf("expected unreadable nested cell 'note' to be hidden")
			}
			if cell.ID == "cost" && !cell.ReadOnly {
				t.Fatalf("expected nested cell 'cost' without write_permission to be read_only")
			}
		}
	}
}
