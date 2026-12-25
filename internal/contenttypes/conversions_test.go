package contenttypes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hydrohq/hydrogo/internal/collections"
)

const convQuoteYAML = `id: conv_quotes
label: Quotes
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: approved}
    - {from: approved, to: converted}
conversions:
  - id: to_order
    label: Convert to Order
    target: conv_orders
    from_states: [approved]
    source_state: converted
    target_state: pending
    permission: sales.quote.convert
    when: "total > 0"
    single: true
    fields:
      customer: customer
      currency: currency
fields:
  - {id: number, label: Number, kind: text, sequence: {prefix: "QT-", pad: 4}}
  - {id: status, label: Status, kind: select, options: [draft, approved, converted]}
  - {id: customer, label: Customer, kind: text, required: true}
  - {id: currency, label: Currency, kind: text}
  - {id: secret_note, label: Secret Note, kind: text, read_permission: sales.margin.read}
  - {id: total, label: Total, kind: number, decimals: 2}
  - id: lines
    label: Lines
    kind: lines
    quantity_field: qty
    unit_price_field: unit_price
    total_field: line_total
    rollup_field: total
    fields:
      - {id: item, label: Item, kind: text, required: true}
      - {id: qty, label: Qty, kind: number, decimals: 2, required: true}
      - {id: unit_price, label: Unit Price, kind: number, decimals: 2, required: true}
      - {id: line_total, label: Total, kind: number, decimals: 2}
      - {id: unit_cost, label: Unit Cost, kind: number, decimals: 2, read_permission: sales.margin.read}
`

const convOrderYAML = `id: conv_orders
label: Orders
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: pending}
    - {from: pending, to: invoiced}
conversions:
  - id: to_invoice
    label: Convert to Invoice
    target: conv_invoices
    from_states: [pending]
    source_state: invoiced
    target_state: draft
    single: true
    fields:
      customer: customer
      currency: currency
fields:
  - {id: number, label: Number, kind: text, sequence: {prefix: "ORD-", pad: 4}}
  - {id: status, label: Status, kind: select, options: [draft, pending, invoiced]}
  - {id: customer, label: Customer, kind: text, required: true}
  - {id: currency, label: Currency, kind: text}
  - {id: source_type, label: Source Type, kind: text}
  - {id: source_id, label: Source ID, kind: text}
  - {id: total, label: Total, kind: number, decimals: 2}
  - id: lines
    label: Lines
    kind: lines
    quantity_field: qty
    unit_price_field: unit_price
    total_field: line_total
    rollup_field: total
    fields:
      - {id: item, label: Item, kind: text, required: true}
      - {id: qty, label: Qty, kind: number, decimals: 2, required: true}
      - {id: unit_price, label: Unit Price, kind: number, decimals: 2, required: true}
      - {id: line_total, label: Total, kind: number, decimals: 2}
      - {id: unit_cost, label: Unit Cost, kind: number, decimals: 2, write_permission: sales.margin.write}
`

const convInvoiceYAML = `id: conv_invoices
label: Invoices
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: issued}
fields:
  - {id: number, label: Number, kind: text, sequence: {prefix: "INV-", pad: 4}}
  - {id: status, label: Status, kind: select, options: [draft, issued]}
  - {id: customer, label: Customer, kind: text, required: true}
  - {id: currency, label: Currency, kind: text}
  - {id: source_type, label: Source Type, kind: text}
  - {id: source_id, label: Source ID, kind: text}
  - {id: total, label: Total, kind: number, decimals: 2}
  - id: lines
    label: Lines
    kind: lines
    quantity_field: qty
    unit_price_field: unit_price
    total_field: line_total
    rollup_field: total
    fields:
      - {id: item, label: Item, kind: text, required: true}
      - {id: qty, label: Qty, kind: number, decimals: 2, required: true}
      - {id: unit_price, label: Unit Price, kind: number, decimals: 2, required: true}
      - {id: line_total, label: Total, kind: number, decimals: 2}
`

func newConversionTestAPI(t *testing.T, perms map[string]bool) (AdminAPI, *spyAuditRecorder) {
	t.Helper()
	service, types := newServiceFor(t, convQuoteYAML, convOrderYAML, convInvoiceYAML)
	auditSpy := &spyAuditRecorder{}
	api := AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: func(*http.Request, bool) bool { return true },
		Can: func(_ *http.Request, perm string) bool {
			if perms == nil {
				return true
			}
			return perms[perm]
		},
		Actor: func(*http.Request) string { return "operator@test.local" },
		Audit: auditSpy,
	}
	return api, auditSpy
}

func doConvert(api AdminAPI, path, body, idemKey string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	w := httptest.NewRecorder()
	serveRoutes(api, w, req)
	return w
}

func serveRoutes(a AdminAPI, w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	for _, route := range a.Routes() {
		mux.Handle(route.Pattern, route.Handler)
	}
	mux.ServeHTTP(w, r)
}

func TestConversionChainExactDecimalAndBacklinks(t *testing.T) {
	api, auditSpy := newConversionTestAPI(t, nil)

	// 1. Create Quote with 3 * 0.1 + 2 * 19.99 = 40.28
	createBody := `{
		"customer": "Acme Corp",
		"currency": "TRY",
		"lines": [
			{"item": "Widget A", "qty": 3, "unit_price": 0.1, "unit_cost": 0.04},
			{"item": "Widget B", "qty": 2, "unit_price": 19.99, "unit_cost": 10.50}
		]
	}`
	w := doConvert(api, "/api/v1/admin/content/conv_quotes", createBody, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("create quote: want 201 got %d: %s", w.Code, w.Body.String())
	}
	var quoteResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &quoteResp)
	quoteID := quoteResp.Data["id"].(string)
	if got := formatAnyNum(quoteResp.Data["total"]); got != "40.28" {
		t.Fatalf("quote total: want 40.28 got %v", quoteResp.Data["total"])
	}

	// 2. Converting while still draft must return 409
	w = doConvert(api, "/api/v1/admin/content/conv_quotes/"+quoteID+"/convert/to_order", `{"version":1}`, "")
	if w.Code != http.StatusConflict {
		t.Fatalf("draft convert: want 409 got %d: %s", w.Code, w.Body.String())
	}

	// 3. Approve quote
	w = doConvert(api, "/api/v1/admin/content/conv_quotes/"+quoteID+"/state", `{"to":"approved","version":1}`, "")
	if w.Code != http.StatusOK {
		t.Fatalf("approve quote: want 200 got %d: %s", w.Code, w.Body.String())
	}

	// 4. Convert Quote -> Order with Idempotency-Key
	w = doConvert(api, "/api/v1/admin/content/conv_quotes/"+quoteID+"/convert/to_order", `{"version":2}`, "idem-quote-order-1")
	if w.Code != http.StatusCreated {
		t.Fatalf("quote->order: want 201 got %d: %s", w.Code, w.Body.String())
	}
	var orderResp struct {
		Data map[string]any `json:"data"`
		Meta map[string]any `json:"meta"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &orderResp)
	orderID := orderResp.Data["id"].(string)
	if orderResp.Data["source_type"] != "conv_quotes" || orderResp.Data["source_id"] != quoteID {
		t.Fatalf("order backlinks wrong: %v", orderResp.Data)
	}
	if orderResp.Data["status"] != "pending" {
		t.Fatalf("order initial target_state: want pending got %v", orderResp.Data["status"])
	}
	if orderResp.Data["number"] != "ORD-0001" {
		t.Fatalf("order sequence: want ORD-0001 got %v", orderResp.Data["number"])
	}
	if got := formatAnyNum(orderResp.Data["total"]); got != "40.28" {
		t.Fatalf("order exact total: want 40.28 got %v", orderResp.Data["total"])
	}
	srcMeta := orderResp.Meta["source"].(map[string]any)
	if srcMeta["status"] != "converted" {
		t.Fatalf("quote source_state: want converted got %v", srcMeta["status"])
	}

	// 5. Replay same Idempotency-Key -> returns same order ID, no duplicate
	w = doConvert(api, "/api/v1/admin/content/conv_quotes/"+quoteID+"/convert/to_order", `{"version":2}`, "idem-quote-order-1")
	if w.Code != http.StatusCreated {
		t.Fatalf("idempotent replay: want 201 got %d: %s", w.Code, w.Body.String())
	}
	var replayResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &replayResp)
	if replayResp.Data["id"] != orderID {
		t.Fatalf("idempotent replay returned different id: want %s got %v", orderID, replayResp.Data["id"])
	}

	// 6. Second convert without idempotency key -> 409 already converted
	w = doConvert(api, "/api/v1/admin/content/conv_quotes/"+quoteID+"/convert/to_order", `{}`, "")
	if w.Code != http.StatusConflict {
		t.Fatalf("second convert: want 409 got %d: %s", w.Code, w.Body.String())
	}

	// 7. Chain Order -> Invoice
	w = doConvert(api, "/api/v1/admin/content/conv_orders/"+orderID+"/convert/to_invoice", `{}`, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("order->invoice: want 201 got %d: %s", w.Code, w.Body.String())
	}
	var invResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &invResp)
	if invResp.Data["source_type"] != "conv_orders" || invResp.Data["source_id"] != orderID {
		t.Fatalf("invoice backlinks wrong: %v", invResp.Data)
	}
	if got := formatAnyNum(invResp.Data["total"]); got != "40.28" {
		t.Fatalf("invoice exact total: want 40.28 got %v", invResp.Data["total"])
	}
	var converts []recordedAudit
	for _, entry := range auditSpy.entries {
		if entry.action == "content.convert" {
			converts = append(converts, entry)
		}
	}
	if len(converts) != 2 {
		t.Fatalf("expected 2 content.convert audit entries, got %+v", converts)
	}
	if converts[0].before["conversion_id"] != "to_order" || converts[1].before["conversion_id"] != "to_invoice" {
		t.Fatalf("unexpected content.convert audit order/ids: %+v", converts)
	}
}

func TestConversionConcurrentSingleGuard(t *testing.T) {
	api, _ := newConversionTestAPI(t, nil)

	w := doConvert(api, "/api/v1/admin/content/conv_quotes", `{"customer":"Race Inc","lines":[{"item":"Item","qty":1,"unit_price":12.34}]}`, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("create quote: %d %s", w.Code, w.Body.String())
	}
	var quoteResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &quoteResp)
	quoteID := quoteResp.Data["id"].(string)

	w = doConvert(api, "/api/v1/admin/content/conv_quotes/"+quoteID+"/state", `{"to":"approved","version":1}`, "")
	if w.Code != http.StatusOK {
		t.Fatalf("approve quote: %d %s", w.Code, w.Body.String())
	}

	const workers = 8
	var wg sync.WaitGroup
	codes := make(chan int, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := doConvert(api, "/api/v1/admin/content/conv_quotes/"+quoteID+"/convert/to_order", `{}`, "")
			codes <- res.Code
		}()
	}
	wg.Wait()
	close(codes)

	createdCount := 0
	conflictCount := 0
	for code := range codes {
		switch code {
		case http.StatusCreated:
			createdCount++
		case http.StatusConflict:
			conflictCount++
		default:
			t.Fatalf("unexpected status code in race test: %d", code)
		}
	}
	if createdCount != 1 || conflictCount != workers-1 {
		t.Fatalf("expected 1 created and %d conflicts, got %d created / %d conflicts", workers-1, createdCount, conflictCount)
	}

	orders, err := api.Service.QueryRecords(httptest.NewRequest(http.MethodGet, "/", nil).Context(), "conv_orders", collections.Query{Limit: 10})
	if err != nil {
		t.Fatalf("query orders: %v", err)
	}
	if len(orders) != 1 {
		t.Fatalf("expected exactly 1 order record, got %d", len(orders))
	}
}

func TestConversionPermissionAndCellFiltering(t *testing.T) {
	// Admin creates & approves quote containing restricted unit_cost
	adminAPI, _ := newConversionTestAPI(t, nil)
	w := doConvert(adminAPI, "/api/v1/admin/content/conv_quotes", `{
		"customer": "Perm Co",
		"lines": [{"item": "SecretItem", "qty": 2, "unit_price": 10.00, "unit_cost": 4.25}]
	}`, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var qResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &qResp)
	quoteID := qResp.Data["id"].(string)

	w = doConvert(adminAPI, "/api/v1/admin/content/conv_quotes/"+quoteID+"/state", `{"to":"approved","version":1}`, "")
	if w.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}

	// Operator without sales.quote.convert -> 403
	noPerm := adminAPI
	noPerm.Can = func(_ *http.Request, perm string) bool { return false }
	w = doConvert(noPerm, "/api/v1/admin/content/conv_quotes/"+quoteID+"/convert/to_order", `{}`, "")
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing permission: want 403 got %d", w.Code)
	}

	// Operator WITH sales.quote.convert but WITHOUT margin read/write -> unit_cost stripped
	limited := adminAPI
	limited.Can = func(_ *http.Request, perm string) bool { return perm == "sales.quote.convert" }
	w = doConvert(limited, "/api/v1/admin/content/conv_quotes/"+quoteID+"/convert/to_order", `{}`, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("limited convert: want 201 got %d: %s", w.Code, w.Body.String())
	}
	var oResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &oResp)
	lines := oResp.Data["lines"].([]any)
	row := lines[0].(map[string]any)
	if _, leaked := row["unit_cost"]; leaked {
		t.Fatalf("restricted cell unit_cost leaked into target order: %v", row)
	}
}

func TestConversionValidationRejectsInvalidConfig(t *testing.T) {
	badTarget := strings.Replace(convQuoteYAML, "target: conv_orders", "target: missing_target", 1)
	if defs, err := loadTestDefs(badTarget); err == nil {
		if _, err = Schemas(defs); err == nil {
			t.Fatalf("expected error for unknown target type")
		}
	}

	badSingle := `id: bad_single_target
label: Bad Target
fields:
  - {id: customer, label: Customer, kind: text}
`
	if defs, err := loadTestDefs(strings.Replace(convQuoteYAML, "target: conv_orders", "target: bad_single_target", 1), badSingle); err == nil {
		if _, err = Schemas(defs); err == nil {
			t.Fatalf("expected error for single: true without source_id field")
		}
	}
}

func loadTestDefs(yamls ...string) ([]Definition, error) {
	var defs []Definition
	for _, y := range yamls {
		var d Definition
		if err := yaml.Unmarshal([]byte(y), &d); err != nil {
			return nil, err
		}
		if err := d.Validate(); err != nil {
			return nil, err
		}
		defs = append(defs, d)
	}
	return defs, nil
}

func formatAnyNum(v any) string {
	b, _ := json.Marshal(v)
	return strings.Trim(string(b), `"`)
}
