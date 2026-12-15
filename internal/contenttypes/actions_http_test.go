package contenttypes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
)

const actionsYAML = `id: orders
label: Orders
title_field: status
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: approved, permission: order.approve,
       inputs: [{id: comment, label: Comment, kind: text, required: true, max_length: 200}]}
    - {from: approved, to: void,
       inputs: [{id: reason, label: Reason, kind: select, required: true, options: [duplicate, error]}]}
actions:
  - id: notify
    label: Notify customer
    scope: record
    permission: order.notify
    when: "status == 'draft'"
    workflow: order_notify
    inputs:
      - {id: message, label: Message, kind: text, required: true, max_length: 40}
      - {id: priority, label: Priority, kind: select, options: [low, high]}
  - id: archive
    label: Archive selection
    scope: bulk
    handler: orders.archive
    inputs:
      - {id: reason, label: Reason, kind: text, required: true}
fields:
  - {id: status, label: Status, kind: select, options: [draft, approved, void], list: true}
  - {id: quantity, label: Quantity, kind: number}
`

// recordingRunner records action executions and can be told to fail or block.
type recordingRunner struct {
	mu     sync.Mutex
	calls  []recordedAction
	output map[string]any
	err    error
	block  chan struct{}
}

type recordedAction struct {
	Workflow string
	Handler  string
	Payload  map[string]any
}

func (r *recordingRunner) RunAction(_ context.Context, workflow, handler string, payload map[string]any) (map[string]any, error) {
	if r.block != nil {
		<-r.block
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, recordedAction{Workflow: workflow, Handler: handler, Payload: payload})
	if r.err != nil {
		return nil, r.err
	}
	return r.output, nil
}

func (r *recordingRunner) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func (r *recordingRunner) last(t *testing.T) recordedAction {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.calls) == 0 {
		t.Fatal("no action ran")
	}
	return r.calls[len(r.calls)-1]
}

func actionMux(t *testing.T, service collections.Service, types []Definition, runner ActionRunner, can func(*http.Request, string) bool) http.Handler {
	t.Helper()
	if can == nil {
		can = func(*http.Request, string) bool { return true }
	}
	return adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll, Can: can,
		ActionRunner: runner, Idempotency: NewMemoryIdempotency(),
		Actor: func(*http.Request) string { return "staff@example.test" },
	})
}

func actionCall(t *testing.T, h http.Handler, path, body string, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, request)
	var decoded map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &decoded)
	return recorder, decoded
}

func newOrder(t *testing.T, h http.Handler, base string) string {
	t.Helper()
	created, body := call(t, h, http.MethodPost, base, `{"quantity":2}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	return data(t, body)["id"].(string)
}

func TestDeclarativeRecordActionRunsWithInputs(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	runner := &recordingRunner{output: map[string]any{"sent": true}}
	admin := actionMux(t, service, types, runner, nil)
	base := AdminAPIPath + "/orders"
	id := newOrder(t, admin, base)

	response, body := actionCall(t, admin, base+"/"+id+"/actions/notify", `{"inputs":{"message":"hello","priority":"high"},"version":1}`, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("action: %d %s", response.Code, response.Body)
	}
	record := data(t, body)
	if record["action"] != "notify" || record["replayed"] != false {
		t.Fatalf("response = %v", record)
	}
	callRecord := runner.last(t)
	if callRecord.Workflow != "order_notify" || callRecord.Handler != "" {
		t.Fatalf("target = %+v", callRecord)
	}
	if callRecord.Payload["record_id"] != id || callRecord.Payload["inputs"].(map[string]any)["priority"] != "high" || callRecord.Payload["actor"] != "staff@example.test" {
		t.Fatalf("payload = %v", callRecord.Payload)
	}
}

func TestDeclarativeActionRefusesInvalidInputsBeforeRunning(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	runner := &recordingRunner{}
	admin := actionMux(t, service, types, runner, nil)
	base := AdminAPIPath + "/orders"
	id := newOrder(t, admin, base)

	for name, payload := range map[string]string{
		"missing required": `{"inputs":{"priority":"low"}}`,
		"unknown input":    `{"inputs":{"message":"hi","sneaky":1}}`,
		"bad enum":         `{"inputs":{"message":"hi","priority":"urgent"}}`,
		"too long":         `{"inputs":{"message":"` + strings.Repeat("x", 41) + `"}}`,
	} {
		response, _ := actionCall(t, admin, base+"/"+id+"/actions/notify", payload, nil)
		if response.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, response.Code, response.Body)
		}
	}
	if runner.count() != 0 {
		t.Fatalf("runner ran %d times for invalid inputs", runner.count())
	}
}

func TestDeclarativeActionChecksPermissionConditionAndVersion(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	runner := &recordingRunner{}
	base := AdminAPIPath + "/orders"

	denied := actionMux(t, service, types, runner, func(_ *http.Request, permission string) bool { return permission != "order.notify" })
	id := newOrder(t, denied, base)
	if response, _ := actionCall(t, denied, base+"/"+id+"/actions/notify", `{"inputs":{"message":"hi"}}`, nil); response.Code != http.StatusForbidden {
		t.Fatalf("permission: %d %s", response.Code, response.Body)
	}

	admin := actionMux(t, service, types, runner, nil)
	if response, _ := actionCall(t, admin, base+"/"+id+"/actions/notify", `{"inputs":{"message":"hi"},"version":99}`, nil); response.Code != http.StatusConflict {
		t.Fatalf("version: %d %s", response.Code, response.Body)
	}
	if response, _ := actionCall(t, admin, base+"/"+id+"/actions/notify", `{"inputs":{"message":"hi"},"version":-1}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("negative version: %d %s", response.Code, response.Body)
	}
	if response, _ := actionCall(t, admin, base+"/unknown/actions/notify", `{"inputs":{"message":"hi"}}`, nil); response.Code != http.StatusNotFound {
		t.Fatalf("unknown type: %d %s", response.Code, response.Body)
	}
	if response, _ := actionCall(t, admin, base+"/"+id+"/actions/nope", `{}`, nil); response.Code != http.StatusNotFound {
		t.Fatalf("unknown action: %d %s", response.Code, response.Body)
	}
	if runner.count() != 0 {
		t.Fatalf("runner ran %d times", runner.count())
	}

	// Move the record off draft: the condition no longer holds.
	if response, _ := call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"approved","version":1,"inputs":{"comment":"ok"}}`); response.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", response.Code, response.Body)
	}
	if response, _ := actionCall(t, admin, base+"/"+id+"/actions/notify", `{"inputs":{"message":"hi"}}`, nil); response.Code != http.StatusForbidden {
		t.Fatalf("condition: %d %s", response.Code, response.Body)
	}
}

func TestDeclarativeActionIdempotency(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	runner := &recordingRunner{}
	admin := actionMux(t, service, types, runner, nil)
	base := AdminAPIPath + "/orders"
	id := newOrder(t, admin, base)
	path := base + "/" + id + "/actions/notify"
	body := `{"inputs":{"message":"hello"}}`
	headers := map[string]string{"Idempotency-Key": "key-1"}

	first, firstBody := actionCall(t, admin, path, body, headers)
	if first.Code != http.StatusOK || data(t, firstBody)["replayed"] != false {
		t.Fatalf("first: %d %s", first.Code, first.Body)
	}
	second, secondBody := actionCall(t, admin, path, body, headers)
	if second.Code != http.StatusOK || data(t, secondBody)["replayed"] != true {
		t.Fatalf("replay: %d %s", second.Code, second.Body)
	}
	if runner.count() != 1 {
		t.Fatalf("runner ran %d times", runner.count())
	}
	if third, _ := actionCall(t, admin, path, `{"inputs":{"message":"other"}}`, headers); third.Code != http.StatusConflict {
		t.Fatalf("reused key with another payload: %d %s", third.Code, third.Body)
	}
	if bad, _ := actionCall(t, admin, path, body, map[string]string{"Idempotency-Key": "bad key with spaces"}); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad key: %d %s", bad.Code, bad.Body)
	}
}

func TestDeclarativeActionIdempotencyUnderConcurrency(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	runner := &recordingRunner{output: map[string]any{"ok": true}}
	admin := actionMux(t, service, types, runner, nil)
	base := AdminAPIPath + "/orders"
	id := newOrder(t, admin, base)
	path := base + "/" + id + "/actions/notify"

	var wg sync.WaitGroup
	var replayed atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response, body := actionCall(t, admin, path, `{"inputs":{"message":"hello"}}`, map[string]string{"Idempotency-Key": "same-key"})
			if response.Code != http.StatusOK {
				t.Errorf("concurrent action: %d %s", response.Code, response.Body)
				return
			}
			if data(t, body)["replayed"] == true {
				replayed.Add(1)
			}
		}()
	}
	wg.Wait()
	if runner.count() != 1 {
		t.Fatalf("runner ran %d times", runner.count())
	}
	if replayed.Load() != 7 {
		t.Fatalf("replayed %d of 7 duplicates", replayed.Load())
	}
}

func TestDeclarativeActionIsFailClosedWithoutARunner(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	admin := actionMux(t, service, types, nil, nil)
	base := AdminAPIPath + "/orders"
	id := newOrder(t, admin, base)
	if response, _ := actionCall(t, admin, base+"/"+id+"/actions/notify", `{"inputs":{"message":"hi"}}`, nil); response.Code != http.StatusNotImplemented {
		t.Fatalf("no runner: %d %s", response.Code, response.Body)
	}
}

func TestBulkDeclarativeAction(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	runner := &recordingRunner{}
	admin := actionMux(t, service, types, runner, nil)
	base := AdminAPIPath + "/orders"
	first := newOrder(t, admin, base)
	second := newOrder(t, admin, base)

	response, body := actionCall(t, admin, BulkActionPath+"/orders/archive", `{"ids":["`+first+`","`+second+`"],"inputs":{"reason":"cleanup"}}`, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("bulk: %d %s", response.Code, response.Body)
	}
	results := data(t, body)["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("results = %v", results)
	}
	callRecord := runner.last(t)
	if callRecord.Handler != "orders.archive" || len(callRecord.Payload["record_ids"].([]string)) != 2 {
		t.Fatalf("bulk payload = %v", callRecord.Payload)
	}

	// The record action cannot run on a selection and vice versa.
	if response, _ := actionCall(t, admin, BulkActionPath+"/orders/notify", `{"ids":["`+first+`"],"inputs":{"message":"hi"}}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("record action as bulk: %d %s", response.Code, response.Body)
	}
	if response, _ := actionCall(t, admin, base+"/"+first+"/actions/archive", `{"inputs":{"reason":"x"}}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("bulk action as record: %d %s", response.Code, response.Body)
	}
	// An empty or oversized selection and a bad version are refused.
	if response, _ := actionCall(t, admin, BulkActionPath+"/orders/archive", `{"ids":[],"inputs":{"reason":"x"}}`, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("empty selection: %d %s", response.Code, response.Body)
	}
	if response, _ := actionCall(t, admin, BulkActionPath+"/orders/archive", `{"ids":["`+first+`"],"versions":{"`+first+`":9},"inputs":{"reason":"x"}}`, nil); response.Code != http.StatusConflict {
		t.Fatalf("bulk version: %d %s", response.Code, response.Body)
	}
	if runner.count() != 1 {
		t.Fatalf("runner ran %d times", runner.count())
	}
}

func TestDeclarativeActionRespectsOwnerIsolation(t *testing.T) {
	const yaml = `id: tickets
label: Tickets
access: {owner: email, all: tickets.read_all}
actions:
  - {id: ping, label: Ping, scope: record, handler: tickets.ping}
  - {id: ping_many, label: Ping many, scope: bulk, handler: tickets.ping_many}
fields:
  - {id: email, label: Email, kind: text}
`
	service, types := newServiceFor(t, yaml)
	runner := &recordingRunner{}
	owner := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Subject:      func(*http.Request) string { return "owner@example.test" },
		ActionRunner: runner, Idempotency: NewMemoryIdempotency(),
	})
	base := AdminAPIPath + "/tickets"
	created, body := call(t, owner, http.MethodPost, base, `{"email":"ignored"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, body)["id"].(string)

	other := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Subject:      func(*http.Request) string { return "other@example.test" },
		ActionRunner: runner, Idempotency: NewMemoryIdempotency(),
	})
	if response, _ := actionCall(t, other, base+"/"+id+"/actions/ping", `{}`, nil); response.Code != http.StatusNotFound {
		t.Fatalf("single isolation: %d %s", response.Code, response.Body)
	}
	if response, _ := actionCall(t, other, BulkActionPath+"/tickets/ping_many", `{"ids":["`+id+`"]}`, nil); response.Code != http.StatusNotFound {
		t.Fatalf("bulk isolation: %d %s", response.Code, response.Body)
	}
	if runner.count() != 0 {
		t.Fatalf("runner ran for a foreign record")
	}
	if response, _ := actionCall(t, owner, base+"/"+id+"/actions/ping", `{}`, nil); response.Code != http.StatusOK {
		t.Fatalf("owner: %d %s", response.Code, response.Body)
	}
}

func TestStateTransitionInputs(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	base := AdminAPIPath + "/orders"
	id := newOrder(t, admin, base)

	missing, _ := call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"approved","version":1}`)
	if missing.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing input: %d %s", missing.Code, missing.Body)
	}
	unknown, _ := call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"approved","version":1,"inputs":{"comment":"ok","extra":"x"}}`)
	if unknown.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown input: %d %s", unknown.Code, unknown.Body)
	}
	ok, body := call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"approved","version":1,"inputs":{"comment":"looks good"}}`)
	if ok.Code != http.StatusOK || data(t, body)["status"] != "approved" {
		t.Fatalf("valid input: %d %s", ok.Code, ok.Body)
	}
	badEnum, _ := call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"void","version":2,"inputs":{"reason":"gremlin"}}`)
	if badEnum.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad enum: %d %s", badEnum.Code, badEnum.Body)
	}
}

func TestDeclarativeActionsAreValidatedWhenTheTypeLoads(t *testing.T) {
	cases := map[string]string{
		"link with target": `id: x
label: X
actions: [{label: Link, href: /x, workflow: w}]
fields: [{id: a, label: A, kind: text}]
`,
		"decoration without scope": `id: x
label: X
actions: [{id: a, label: A, workflow: w}]
fields: [{id: a, label: A, kind: text}]
`,
		"two targets": `id: x
label: X
actions: [{id: a, label: A, scope: record, workflow: w, handler: h}]
fields: [{id: a, label: A, kind: text}]
`,
		"input without label": `id: x
label: X
actions: [{id: a, label: A, scope: record, workflow: w, inputs: [{id: i, kind: text}]}]
fields: [{id: a, label: A, kind: text}]
`,
		"transition input wrong kind": `id: x
label: X
states:
  field: status
  initial: draft
  transitions: [{from: draft, to: done, inputs: [{id: i, label: I, kind: object}]}]
fields:
  - {id: status, label: Status, kind: select, options: [draft, done]}
`,
	}
	for name, yaml := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "x.yaml"), []byte(yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadDir(dir); err == nil {
				t.Fatal("invalid definition was accepted")
			}
		})
	}
}

func TestBulkActionErrorMapping(t *testing.T) {
	service, types := newServiceFor(t, actionsYAML)
	runner := &recordingRunner{err: errors.New("upstream down")}
	admin := actionMux(t, service, types, runner, nil)
	base := AdminAPIPath + "/orders"
	id := newOrder(t, admin, base)
	response, _ := actionCall(t, admin, BulkActionPath+"/orders/archive", fmt.Sprintf(`{"ids":[%q],"inputs":{"reason":"x"}}`, id), nil)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("runner failure: %d %s", response.Code, response.Body)
	}
}

func TestAdminMetadataExposesActionWhenCondition(t *testing.T) {
	defs, err := loadDefinitionFile(t, actionsYAML)
	if err != nil {
		t.Fatal(err)
	}
	collection := defs[0].AdminCollection()
	var notify *adminstudioActionAlias
	for i := range collection.Actions {
		if collection.Actions[i].ID == "notify" {
			notify = &adminstudioActionAlias{When: collection.Actions[i].When}
		}
	}
	if notify == nil || notify.When != "status == 'draft'" {
		t.Fatalf("admin action metadata lost when condition: %+v", collection.Actions)
	}
}

type adminstudioActionAlias struct{ When string }
