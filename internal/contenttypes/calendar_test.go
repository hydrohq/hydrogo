package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
)

// callHeaders is call with request headers (for Idempotency-Key and Subject).
func callHeaders(t *testing.T, h http.Handler, method, path, body string, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, request)
	var decoded map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &decoded)
	return recorder, decoded
}

func calendarQuery(values url.Values) string {
	return AdminAPIPath + "/booking/calendar?" + values.Encode()
}

const calendarBookings = `id: booking
label: Booking
title_field: title
fields:
  - {id: title, label: Title, kind: text}
  - {id: room, label: Room, kind: text, filterable: true}
  - {id: starts_at, label: Starts, kind: datetime, required: true}
  - {id: ends_at, label: Ends, kind: datetime, required: true}
views:
  calendar:
    label: Bookings
    starts_at: starts_at
    ends_at: ends_at
    resource_field: room
    title_field: title
`

const calendarPrivateTitle = `id: booking
label: Booking
title_field: title
fields:
  - {id: title, label: Title, kind: text, read_permission: booking.title.read}
  - {id: room, label: Room, kind: text}
  - {id: starts_at, label: Starts, kind: datetime, required: true}
  - {id: ends_at, label: Ends, kind: datetime, required: true}
views:
  calendar:
    starts_at: starts_at
    ends_at: ends_at
    resource_field: room
`

const calendarShifts = `id: shift
label: Shift
fields:
  - {id: owner, label: Owner, kind: text}
  - {id: room, label: Room, kind: text}
  - {id: starts_at, label: Starts, kind: datetime, required: true}
  - {id: ends_at, label: Ends, kind: datetime, required: true}
access:
  owner: owner
  all: shifts.read_all
views:
  calendar:
    starts_at: starts_at
    ends_at: ends_at
    resource_field: room
`

const calendarReminders = `id: reminder
label: Reminder
fields:
  - {id: note, label: Note, kind: text}
  - {id: starts_at, label: Starts, kind: datetime, required: true}
  - {id: ends_at, label: Ends, kind: datetime, required: true}
views:
  calendar:
    starts_at: starts_at
    ends_at: ends_at
`

func loadDefinitionFile(t *testing.T, content string) ([]Definition, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "type.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadDir(dir)
}

func TestCalendarViewDefinitionValidation(t *testing.T) {
	if _, err := loadDefinitionFile(t, calendarBookings); err != nil {
		t.Fatalf("valid calendar definition: %v", err)
	}
	fields := `  - {id: title, label: Title, kind: text}
  - {id: room, label: Room, kind: text}
  - {id: starts_at, label: Starts, kind: datetime}
  - {id: ends_at, label: Ends, kind: datetime}
  - {id: day, label: Day, kind: date}
  - {id: seats, label: Seats, kind: number}
  - {id: guests, label: Guests, kind: relation, to: booking, many: true}
`
	cases := []struct {
		name    string
		view    string
		wantErr bool
	}{
		{"valid", "starts_at: starts_at\n    ends_at: ends_at", false},
		{"starts_at missing", "ends_at: ends_at", true},
		{"starts_at unknown", "starts_at: nope\n    ends_at: ends_at", true},
		{"starts_at not datetime", "starts_at: day\n    ends_at: ends_at", true},
		{"ends_at not datetime", "starts_at: starts_at\n    ends_at: title", true},
		{"same field", "starts_at: starts_at\n    ends_at: starts_at", true},
		{"title unknown", "starts_at: starts_at\n    ends_at: ends_at\n    title_field: nope", true},
		{"title not text", "starts_at: starts_at\n    ends_at: ends_at\n    title_field: seats", true},
		{"resource unknown", "starts_at: starts_at\n    ends_at: ends_at\n    resource_field: nope", true},
		{"resource number", "starts_at: starts_at\n    ends_at: ends_at\n    resource_field: seats", true},
		{"resource many relation", "starts_at: starts_at\n    ends_at: ends_at\n    resource_field: guests", true},
		{"resource select", "starts_at: starts_at\n    ends_at: ends_at\n    resource_field: room", false},
		{"unknown key", "starts_at: starts_at\n    ends_at: ends_at\n    bogus: yes", true},
		{"bad id", "id: Not A View\n    starts_at: starts_at\n    ends_at: ends_at", true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			content := "id: booking\nlabel: Booking\nfields:\n" + fields + "views:\n  calendar:\n    " + test.view + "\n"
			_, err := loadDefinitionFile(t, content)
			if test.wantErr && err == nil {
				t.Fatal("expected an invalid definition")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func createBooking(t *testing.T, service collections.Service, values map[string]any) collections.Record {
	t.Helper()
	record, err := service.CreateRecord(context.Background(), "booking", values)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestCalendarRangeQuery(t *testing.T) {
	service, types := newServiceFor(t, calendarBookings, adminFAQ)
	createBooking(t, service, map[string]any{"title": "A", "room": "room-1", "starts_at": "2026-03-02T09:00:00Z", "ends_at": "2026-03-02T10:00:00Z"})
	createBooking(t, service, map[string]any{"title": "B", "room": "room-1", "starts_at": "2026-03-02T10:00:00Z", "ends_at": "2026-03-02T11:00:00Z"})
	createBooking(t, service, map[string]any{"title": "C", "room": "room-2", "starts_at": "2026-03-02T09:30:00Z", "ends_at": "2026-03-02T10:30:00Z"})
	createBooking(t, service, map[string]any{"title": "D", "room": "room-1", "starts_at": "2026-03-01T09:00:00Z", "ends_at": "2026-03-01T10:00:00Z"})
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})

	titles := func(values url.Values) ([]string, map[string]any) {
		t.Helper()
		recorder, body := call(t, admin, http.MethodGet, calendarQuery(values), "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", values.Encode(), recorder.Code, recorder.Body)
		}
		result := []string{}
		for _, item := range body["data"].([]any) {
			record := item.(map[string]any)
			if title, ok := record["title"].(string); ok {
				result = append(result, title)
			}
		}
		return result, body["metadata"].(map[string]any)
	}
	window := func(from, to string) url.Values {
		return url.Values{"from": {from}, "to": {to}}
	}

	if got, _ := titles(window("2026-03-02T09:15", "2026-03-02T09:45")); len(got) != 2 || got[0] != "A" || got[1] != "C" {
		t.Fatalf("overlaps: %v", got)
	}
	// [from, to) boundary: B starts exactly at to and does not overlap.
	if got, _ := titles(window("2026-03-02T09:00", "2026-03-02T10:00")); len(got) != 2 || got[0] != "A" || got[1] != "C" {
		t.Fatalf("boundary: %v", got)
	}
	// C runs 09:30-10:30, so it still overlaps a 10:00-11:00 window; B only.
	if got, _ := titles(window("2026-03-02T10:00", "2026-03-02T11:00")); len(got) != 2 || got[0] != "C" || got[1] != "B" {
		t.Fatalf("later window: %v", got)
	}
	narrowed := window("2026-03-02T09:15", "2026-03-02T09:45")
	narrowed.Set("resource", "room-2")
	if got, _ := titles(narrowed); len(got) != 1 || got[0] != "C" {
		t.Fatalf("resource: %v", got)
	}
	paged := window("2026-03-02T09:00", "2026-03-02T11:00")
	paged.Set("limit", "1")
	got, meta := titles(paged)
	if len(got) != 1 || got[0] != "A" || meta["has_more"] != true {
		t.Fatalf("limit: %v %v", got, meta)
	}

	for name, values := range map[string]url.Values{
		"missing from":  {"to": {"2026-03-02T10:00"}},
		"missing to":    {"from": {"2026-03-02T09:00"}},
		"backwards":     {"from": {"2026-03-02T10:00"}, "to": {"2026-03-02T09:00"}},
		"equal":         {"from": {"2026-03-02T09:00"}, "to": {"2026-03-02T09:00"}},
		"bad time":      {"from": {"yesterday"}, "to": {"2026-03-02T10:00"}},
		"limit zero":    {"from": {"2026-03-02T09:00"}, "to": {"2026-03-02T10:00"}, "limit": {"0"}},
		"limit too big": {"from": {"2026-03-02T09:00"}, "to": {"2026-03-02T10:00"}, "limit": {"501"}},
		"offset":        {"from": {"2026-03-02T09:00"}, "to": {"2026-03-02T10:00"}, "offset": {"-1"}},
	} {
		if recorder, _ := call(t, admin, http.MethodGet, calendarQuery(values), ""); recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", name, recorder.Code, recorder.Body)
		}
	}
	// A type without a calendar view has no calendar endpoint.
	if recorder, _ := call(t, admin, http.MethodGet, AdminAPIPath+"/faq/calendar?from=2026-03-02&to=2026-03-03", ""); recorder.Code != http.StatusNotFound {
		t.Fatalf("type without calendar: %d", recorder.Code)
	}
}

func TestCalendarQueryWithoutResourceAndHiddenFields(t *testing.T) {
	service, types := newServiceFor(t, calendarPrivateTitle, calendarReminders)
	if _, err := service.CreateRecord(context.Background(), "booking", map[string]any{"title": "Secret", "room": "room-1", "starts_at": "2026-03-02T09:00:00Z", "ends_at": "2026-03-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	// No permission checker: read_permission fails closed and hides the title.
	recorder, body := call(t, admin, http.MethodGet, calendarQuery(url.Values{"from": {"2026-03-02T08:00"}, "to": {"2026-03-02T11:00"}}), "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("calendar: %d %s", recorder.Code, recorder.Body)
	}
	record := body["data"].([]any)[0].(map[string]any)
	if _, present := record["title"]; present {
		t.Fatalf("hidden field leaked: %v", record)
	}
	if record["starts_at"] == nil {
		t.Fatalf("visible field missing: %v", record)
	}
	// A calendar without resource_field has no resource filter.
	if recorder, _ := call(t, admin, http.MethodGet, AdminAPIPath+"/reminder/calendar?resource=x&from=2026-03-02&to=2026-03-03", ""); recorder.Code != http.StatusBadRequest {
		t.Fatalf("resource without resource_field: %d", recorder.Code)
	}
}

func TestCalendarRespectsOwnerRestriction(t *testing.T) {
	service, types := newServiceFor(t, calendarShifts)
	ctx := context.Background()
	for _, data := range []map[string]any{
		{"owner": "alice@example.com", "room": "a", "starts_at": "2026-03-02T09:00:00Z", "ends_at": "2026-03-02T10:00:00Z"},
		{"owner": "bob@example.com", "room": "b", "starts_at": "2026-03-02T09:00:00Z", "ends_at": "2026-03-02T10:00:00Z"},
	} {
		if _, err := service.CreateRecord(ctx, "shift", data); err != nil {
			t.Fatal(err)
		}
	}
	subject := func(r *http.Request) string { return r.Header.Get("X-Owner") }
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Subject: subject})
	query := AdminAPIPath + "/shift/calendar?from=2026-03-02T00:00&to=2026-03-03T00:00"
	recorder, body := callHeaders(t, admin, http.MethodGet, query, "", map[string]string{"X-Owner": "alice@example.com"})
	if recorder.Code != http.StatusOK {
		t.Fatalf("calendar: %d %s", recorder.Code, recorder.Body)
	}
	items := body["data"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["owner"] != "alice@example.com" {
		t.Fatalf("owner restriction: %v", items)
	}
	if recorder, _ := call(t, admin, http.MethodGet, query, ""); recorder.Code != http.StatusForbidden {
		t.Fatalf("no identity: %d", recorder.Code)
	}
}

// calendarKey mints a fresh Idempotency-Key for a calendar write, which the
// type requires.
func calendarKey() string { return "auto-" + strconv.FormatInt(calendarKeySeq.Add(1), 10) }

var calendarKeySeq atomic.Int64

// calendarCall performs a calendar write with a fresh Idempotency-Key.
func calendarCall(t *testing.T, admin http.Handler, method, path, payload string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	return callHeaders(t, admin, method, path, payload, map[string]string{"Idempotency-Key": calendarKey()})
}

func TestCalendarCreateConflictAndAdjacentSlots(t *testing.T) {
	service, types := newServiceFor(t, calendarBookings)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/booking"
	first, body := calendarCall(t, admin, http.MethodPost, base, `{"title":"A","room":"room-1","starts_at":"2026-03-02T09:00","ends_at":"2026-03-02T10:00"}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", first.Code, first.Body)
	}
	firstID := data(t, body)["id"].(string)

	conflict, body := calendarCall(t, admin, http.MethodPost, base, `{"title":"B","room":"room-1","starts_at":"2026-03-02T09:30","ends_at":"2026-03-02T10:30"}`)
	if conflict.Code != http.StatusConflict || body["code"] != "calendar_conflict" || body["request_id"] == nil {
		t.Fatalf("conflict: %d %s", conflict.Code, conflict.Body)
	}
	fields := body["fields"].(map[string]any)
	if fields["record_id"] != firstID || fields["resource"] != "room-1" || fields["starts_at"] != "2026-03-02T09:00:00Z" || fields["ends_at"] != "2026-03-02T10:00:00Z" {
		t.Fatalf("conflict fields: %v", fields)
	}
	if count, _ := service.QueryRecords(context.Background(), "booking", collections.Query{Limit: 100}); len(count) != 1 {
		t.Fatalf("conflict wrote a record: %d", len(count))
	}
	// Adjacent slots and other resources are allowed.
	if recorder, _ := calendarCall(t, admin, http.MethodPost, base, `{"title":"C","room":"room-1","starts_at":"2026-03-02T10:00","ends_at":"2026-03-02T11:00"}`); recorder.Code != http.StatusCreated {
		t.Fatalf("adjacent: %d %s", recorder.Code, recorder.Body)
	}
	if recorder, _ := calendarCall(t, admin, http.MethodPost, base, `{"title":"D","room":"room-2","starts_at":"2026-03-02T09:30","ends_at":"2026-03-02T10:30"}`); recorder.Code != http.StatusCreated {
		t.Fatalf("other resource: %d %s", recorder.Code, recorder.Body)
	}
	// Missing times fail closed.
	if recorder, _ := calendarCall(t, admin, http.MethodPost, base, `{"title":"E","room":"room-1","starts_at":"2026-03-02T12:00"}`); recorder.Code != http.StatusBadRequest {
		t.Fatalf("missing ends_at: %d %s", recorder.Code, recorder.Body)
	}
	if recorder, _ := calendarCall(t, admin, http.MethodPost, base, `{"title":"E","room":"room-1","starts_at":"2026-03-02T12:00","ends_at":"2026-03-02T11:00"}`); recorder.Code != http.StatusBadRequest {
		t.Fatalf("backwards window: %d %s", recorder.Code, recorder.Body)
	}
}

func TestCalendarUpdateRequiresVersion(t *testing.T) {
	service, types := newServiceFor(t, calendarBookings)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/booking"
	_, body := calendarCall(t, admin, http.MethodPost, base, `{"title":"A","room":"room-1","starts_at":"2026-03-02T09:00","ends_at":"2026-03-02T10:00"}`)
	id := data(t, body)["id"].(string)

	// No version: refused rather than silently overwriting.
	missing, body := calendarCall(t, admin, http.MethodPut, base+"/"+id, `{"title":"A2","room":"room-1","starts_at":"2026-03-02T09:00","ends_at":"2026-03-02T10:00"}`)
	if missing.Code != http.StatusConflict || body["fields"].(map[string]any)["version"] != "required" {
		t.Fatalf("missing version: %d %s", missing.Code, missing.Body)
	}
	updated, body := calendarCall(t, admin, http.MethodPut, base+"/"+id, `{"version":1,"title":"A2","room":"room-1","starts_at":"2026-03-02T09:00","ends_at":"2026-03-02T10:00"}`)
	if updated.Code != http.StatusOK || data(t, body)["title"] != "A2" {
		t.Fatalf("update: %d %s", updated.Code, updated.Body)
	}
	// A second record holds 11:00-12:00; moving the first onto it conflicts.
	_, other := calendarCall(t, admin, http.MethodPost, base, `{"title":"B","room":"room-1","starts_at":"2026-03-02T11:00","ends_at":"2026-03-02T12:00"}`)
	otherID := data(t, other)["id"].(string)
	conflict, body := calendarCall(t, admin, http.MethodPut, base+"/"+id, `{"version":2,"title":"A3","room":"room-1","starts_at":"2026-03-02T10:30","ends_at":"2026-03-02T11:30"}`)
	if conflict.Code != http.StatusConflict || body["code"] != "calendar_conflict" || body["fields"].(map[string]any)["record_id"] != otherID {
		t.Fatalf("update conflict: %d %s", conflict.Code, conflict.Body)
	}
	stored, err := service.GetRecord(context.Background(), "booking", id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Data["title"] != "A2" || stored.Version != 2 {
		t.Fatalf("conflicted update was partially written: %v", stored)
	}
}

func TestCalendarIdempotentReplay(t *testing.T) {
	service, types := newServiceFor(t, calendarBookings)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, WriteIdempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex()})
	base := AdminAPIPath + "/booking"
	payload := `{"title":"A","room":"room-1","starts_at":"2026-03-02T09:00","ends_at":"2026-03-02T10:00"}`
	first, body := callHeaders(t, admin, http.MethodPost, base, payload, map[string]string{"Idempotency-Key": "create-1"})
	if first.Code != http.StatusCreated {
		t.Fatalf("first: %d %s", first.Code, first.Body)
	}
	id := data(t, body)["id"].(string)
	replay, body := callHeaders(t, admin, http.MethodPost, base, payload, map[string]string{"Idempotency-Key": "create-1"})
	if replay.Code != http.StatusCreated || data(t, body)["id"] != id {
		t.Fatalf("replay: %d %s", replay.Code, replay.Body)
	}
	if count, _ := service.QueryRecords(context.Background(), "booking", collections.Query{Limit: 100}); len(count) != 1 {
		t.Fatalf("replay wrote another record: %d", len(count))
	}
	// The payload spelling works too, and the same key replayed for an update
	// returns the updated record with 200.
	update := `{"version":1,"title":"A2","idempotency_key":"update-1","room":"room-1","starts_at":"2026-03-02T09:00","ends_at":"2026-03-02T10:00"}`
	updated, body := call(t, admin, http.MethodPut, base+"/"+id, update)
	if updated.Code != http.StatusOK || data(t, body)["version"] != float64(2) {
		t.Fatalf("update: %d %s", updated.Code, updated.Body)
	}
	repeated, body := call(t, admin, http.MethodPut, base+"/"+id, update)
	if repeated.Code != http.StatusOK || data(t, body)["version"] != float64(2) || data(t, body)["title"] != "A2" {
		t.Fatalf("update replay: %d %s", repeated.Code, repeated.Body)
	}
	if empty, _ := callHeaders(t, admin, http.MethodPost, base, payload, map[string]string{"Idempotency-Key": ""}); empty.Code != http.StatusBadRequest {
		t.Fatalf("empty key: %d", empty.Code)
	}
	if long, _ := callHeaders(t, admin, http.MethodPost, base, payload, map[string]string{"Idempotency-Key": strings.Repeat("k", MaxIdempotencyKeyBytes+1)}); long.Code != http.StatusBadRequest {
		t.Fatalf("oversized key: %d", long.Code)
	}
}

func TestCalendarConcurrentCreatesKeepOneSlot(t *testing.T) {
	service, types := newServiceFor(t, calendarBookings)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, WriteIdempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex()})
	base := AdminAPIPath + "/booking"
	const writers = 8
	codes := make(chan int, writers)
	var start sync.WaitGroup
	start.Add(1)
	var done sync.WaitGroup
	for index := 0; index < writers; index++ {
		done.Add(1)
		go func() {
			defer done.Done()
			start.Wait()
			recorder, _ := calendarCall(t, admin, http.MethodPost, base, `{"title":"T","room":"room-1","starts_at":"2026-03-02T09:00","ends_at":"2026-03-02T10:00"}`)
			codes <- recorder.Code
		}()
	}
	start.Done()
	done.Wait()
	close(codes)
	created, conflicts := 0, 0
	for code := range codes {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflicts++
		default:
			t.Fatalf("unexpected status %d", code)
		}
	}
	if created != 1 || conflicts != writers-1 {
		t.Fatalf("created=%d conflicts=%d", created, conflicts)
	}
	records, err := service.QueryRecords(context.Background(), "booking", collections.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("store holds %d records", len(records))
	}
}

func TestKeyedMutexSerializesAndCleansUp(t *testing.T) {
	locks := NewKeyedMutex()
	var active, peak int
	var mu sync.Mutex
	var wait sync.WaitGroup
	for index := 0; index < 8; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			unlock := locks.Lock("same")
			mu.Lock()
			active++
			if active > peak {
				peak = active
			}
			mu.Unlock()
			mu.Lock()
			active--
			mu.Unlock()
			unlock()
		}()
	}
	wait.Wait()
	if peak != 1 {
		t.Fatalf("peak concurrency %d", peak)
	}
	if locks.Len() != 0 {
		t.Fatalf("locks left behind: %d", locks.Len())
	}
	if unlock := locks.Lock("other"); unlock != nil {
		unlock()
	}
	if locks.Len() != 0 {
		t.Fatalf("locks left behind after reuse: %d", locks.Len())
	}
}

const publicCalendarSlots = `id: slots
label: Slots
public: true
access_rules:
  list: "public"
  read: "public"
  create: "public"
  update: "public"
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: room, label: Room, kind: text}
  - {id: starts_at, label: Starts, kind: datetime, required: true}
  - {id: ends_at, label: Ends, kind: datetime, required: true}
views:
  calendar:
    starts_at: starts_at
    ends_at: ends_at
    resource_field: room
`

// TestCalendarWritePathsShareTheSlotGuard covers the routes that used to bypass
// the guard: an admin batch operation and a public mutation both refuse an
// overlapping slot, because the check lives in the shared save path.
func TestCalendarWritePathsShareTheSlotGuard(t *testing.T) {
	service, types := newServiceFor(t, publicCalendarSlots)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/slots"
	seed := `{"title":"A","room":"r1","starts_at":"2026-05-01T09:00","ends_at":"2026-05-01T10:00"}`
	if created, body := calendarCall(t, admin, http.MethodPost, base, seed); created.Code != http.StatusCreated {
		t.Fatalf("seed: %d %s", created.Code, created.Body)
	} else {
		_ = body
	}

	// Admin batch: a calendar create needs a key, and an overlapping create
	// fails the whole operation and writes nothing.
	batch := `{"operations":[{"op":"create","type":"slots","fields":{"title":"B","room":"r1","starts_at":"2026-05-01T09:30","ends_at":"2026-05-01T10:30"}}]}`
	if response, _ := call(t, admin, http.MethodPost, BatchPath, batch); response.Code != http.StatusBadRequest {
		t.Fatalf("batch accepted a calendar create without a key: %d %s", response.Code, response.Body)
	}
	if response, _ := callHeaders(t, admin, http.MethodPost, BatchPath, batch, map[string]string{"Idempotency-Key": "batch-overlap-1"}); response.Code == http.StatusOK || response.Code == http.StatusCreated {
		t.Fatalf("batch accepted an overlapping slot: %d %s", response.Code, response.Body)
	}
	if count, _ := service.QueryRecords(context.Background(), "slots", collections.Query{Limit: 100}); len(count) != 1 {
		t.Fatalf("batch wrote %d records, want 1", len(count))
	}

	// Public API: the same overlap is a 409, and a free slot still succeeds.
	public := baasPublicMux(PublicAPI{Service: service, Types: types, ResolvePrincipal: testPrincipalResolver, Idempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex()})
	overlap := `{"title":"C","room":"r1","starts_at":"2026-05-01T09:00:00Z","ends_at":"2026-05-01T09:45:00Z"}`
	if response, _ := call(t, public, http.MethodPost, "/api/v1/content/slots", overlap); response.Code != http.StatusBadRequest {
		t.Fatalf("public calendar create without a key = %d %s, want 400", response.Code, response.Body)
	}
	if response, _ := callHeaders(t, public, http.MethodPost, "/api/v1/content/slots", overlap, map[string]string{"Idempotency-Key": "public-overlap-1"}); response.Code != http.StatusConflict {
		t.Fatalf("public overlap = %d %s, want 409", response.Code, response.Body)
	}
	free := `{"title":"D","room":"r1","starts_at":"2026-05-01T10:00:00Z","ends_at":"2026-05-01T11:00:00Z"}`
	if response, _ := callHeaders(t, public, http.MethodPost, "/api/v1/content/slots", free, map[string]string{"Idempotency-Key": "public-free-1"}); response.Code != http.StatusCreated {
		t.Fatalf("public free slot = %d %s", response.Code, response.Body)
	}
	// A public retry with the same key replays the record instead of writing
	// another one.
	replay, body := callHeaders(t, public, http.MethodPost, "/api/v1/content/slots", free, map[string]string{"Idempotency-Key": "public-free-1"})
	if replay.Code != http.StatusCreated || data(t, body)["title"] != "D" {
		t.Fatalf("public replay = %d %s", replay.Code, replay.Body)
	}
	if count, _ := service.QueryRecords(context.Background(), "slots", collections.Query{Limit: 100}); len(count) != 2 {
		t.Fatalf("public replay wrote %d records, want 2", len(count))
	}
}

// TestCalendarIdempotencyKeyIsRequiredAndBound covers the reservation contract:
// a calendar write needs a key, and the key cannot be reused for a different
// request.
func TestCalendarIdempotencyKeyIsRequiredAndBound(t *testing.T) {
	service, types := newServiceFor(t, calendarBookings)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, WriteIdempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex()})
	base := AdminAPIPath + "/booking"

	missing, body := call(t, admin, http.MethodPost, base, `{"title":"A","room":"room-1","starts_at":"2026-06-01T09:00","ends_at":"2026-06-01T10:00"}`)
	if missing.Code != http.StatusBadRequest || body["code"] != "idempotency_key_required" {
		t.Fatalf("missing key = %d %s, want 400", missing.Code, missing.Body)
	}

	first, body := callHeaders(t, admin, http.MethodPost, base, `{"title":"A","room":"room-1","starts_at":"2026-06-01T09:00","ends_at":"2026-06-01T10:00"}`, map[string]string{"Idempotency-Key": "res-1"})
	if first.Code != http.StatusCreated {
		t.Fatalf("first: %d %s", first.Code, first.Body)
	}
	id := data(t, body)["id"].(string)

	// Same key, different payload: a conflict, not a replay.
	different := `{"title":"A2","room":"room-1","starts_at":"2026-06-01T09:00","ends_at":"2026-06-01T10:00"}`
	reused, body := callHeaders(t, admin, http.MethodPost, base, different, map[string]string{"Idempotency-Key": "res-1"})
	if reused.Code != http.StatusConflict || body["code"] != "idempotency_conflict" {
		t.Fatalf("reused key = %d %s, want 409", reused.Code, reused.Body)
	}

	// Same key on another record (an update) is the same conflict.
	update := `{"version":1,"title":"A","room":"room-1","starts_at":"2026-06-01T09:00","ends_at":"2026-06-01T10:00"}`
	if response, _ := callHeaders(t, admin, http.MethodPut, base+"/"+id, update, map[string]string{"Idempotency-Key": "res-1"}); response.Code != http.StatusConflict {
		t.Fatalf("key reused on an update = %d %s", response.Code, response.Body)
	}

	// A key for the update works on its own.
	if response, _ := callHeaders(t, admin, http.MethodPut, base+"/"+id, update, map[string]string{"Idempotency-Key": "res-2"}); response.Code != http.StatusOK {
		t.Fatalf("update with its own key = %d %s", response.Code, response.Body)
	}
}

const calendarReleased = `id: booking
label: Booking
fields:
  - {id: title, label: Title, kind: text}
  - {id: room, label: Room, kind: text}
  - {id: status, label: Status, kind: select, options: [booked, cancelled]}
  - {id: starts_at, label: Starts, kind: datetime, required: true}
  - {id: ends_at, label: Ends, kind: datetime, required: true}
states:
  field: status
  initial: booked
  transitions:
    - {from: booked, to: cancelled}
views:
  calendar:
    starts_at: starts_at
    ends_at: ends_at
    resource_field: room
    released_states: [cancelled]
`

// TestCalendarReleasedStateFreesTheSlot covers a cancelled reservation: the
// slot is not blocked forever, while any other state still holds it.
func TestCalendarReleasedStateFreesTheSlot(t *testing.T) {
	service, types := newServiceFor(t, calendarReleased)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, WriteIdempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex()})
	base := AdminAPIPath + "/booking"
	slot := `"room":"room-1","starts_at":"2026-07-01T09:00","ends_at":"2026-07-01T10:00"`

	first, body := callHeaders(t, admin, http.MethodPost, base, `{"title":"A","status":"booked",`+slot+`}`, map[string]string{"Idempotency-Key": "released-1"})
	if first.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", first.Code, first.Body)
	}
	id := data(t, body)["id"].(string)

	// A second booking of the same slot is refused while the first is booked.
	if response, _ := callHeaders(t, admin, http.MethodPost, base, `{"title":"B",`+slot+`}`, map[string]string{"Idempotency-Key": "released-2"}); response.Code != http.StatusConflict {
		t.Fatalf("booked slot accepted a second reservation: %d %s", response.Code, response.Body)
	}

	if cancelled, _ := call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"cancelled","version":1}`); cancelled.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", cancelled.Code, cancelled.Body)
	}

	// Now the same slot can be booked again.
	second, body := callHeaders(t, admin, http.MethodPost, base, `{"title":"C",`+slot+`}`, map[string]string{"Idempotency-Key": "released-3"})
	if second.Code != http.StatusCreated {
		t.Fatalf("released slot was not bookable: %d %s", second.Code, second.Body)
	}
	if data(t, body)["title"] != "C" {
		t.Fatalf("unexpected record: %v", data(t, body))
	}
}

// TestCalendarReleasedStatesDefinition covers the validation of released_states.
func TestCalendarReleasedStatesDefinition(t *testing.T) {
	if _, err := loadDefinitionFile(t, calendarReleased); err != nil {
		t.Fatalf("valid released_states rejected: %v", err)
	}
	if _, err := loadDefinitionFile(t, strings.Replace(calendarReleased, "released_states: [cancelled]", "released_states: [nope]", 1)); err == nil {
		t.Fatal("unknown released state accepted")
	}
	// The initial state is a live reservation; listing it would open every
	// new slot to a second booking.
	initial := strings.Replace(calendarReleased, "released_states: [cancelled]", "released_states: [booked]", 1)
	if _, err := loadDefinitionFile(t, initial); err == nil {
		t.Fatal("initial state accepted as released")
	}
	// A released state must be terminal.
	nonTerminal := strings.Replace(calendarReleased, "    - {from: booked, to: cancelled}", "    - {from: booked, to: cancelled}\n    - {from: cancelled, to: booked}", 1)
	if _, err := loadDefinitionFile(t, nonTerminal); err == nil {
		t.Fatal("non-terminal released state accepted")
	}
	noStates := strings.Replace(calendarReleased, `states:
  field: status
  initial: booked
  transitions:
    - {from: booked, to: cancelled}
`, "", 1)
	if _, err := loadDefinitionFile(t, noStates); err == nil {
		t.Fatal("released_states without states accepted")
	}
}

const calendarAmend = `id: amend_slots
label: Amend Slots
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: posted}
    - {from: posted, to: cancelled}
  amend:
    cancel_state: cancelled
    amended_from_field: amended_from
fields:
  - {id: title, label: Title, kind: text}
  - {id: status, label: Status, kind: select, options: [draft, posted, cancelled]}
  - {id: amended_from, label: Amended From, kind: relation, to: amend_slots}
  - {id: room, label: Room, kind: text}
  - {id: starts_at, label: Starts, kind: datetime, required: true}
  - {id: ends_at, label: Ends, kind: datetime, required: true}
views:
  calendar:
    starts_at: starts_at
    ends_at: ends_at
    resource_field: room
`

// TestCalendarAmendUsesTheSlotGuard covers the amend route: the new draft takes
// the source record's slot through the same guard, so the slot stays protected
// and the source's own overlap does not block the amend.
func TestCalendarAmendUsesTheSlotGuard(t *testing.T) {
	service, types := newServiceFor(t, calendarAmend)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, WriteIdempotency: NewIdempotencyStore(8), CalendarLocks: NewKeyedMutex(), Can: func(*http.Request, string) bool { return true }})
	base := AdminAPIPath + "/amend_slots"
	slot := `"room":"room-1","starts_at":"2026-08-01T09:00","ends_at":"2026-08-01T10:00"`

	_, body := callHeaders(t, admin, http.MethodPost, base, `{"title":"A","status":"draft",`+slot+`}`, map[string]string{"Idempotency-Key": "amend-slot-1"})
	id := data(t, body)["id"].(string)
	if posted, _ := call(t, admin, http.MethodPost, base+"/"+id+"/state", `{"to":"posted","version":1}`); posted.Code != http.StatusOK {
		t.Fatalf("post: %d %s", posted.Code, posted.Body)
	}

	amended, body := call(t, admin, http.MethodPost, base+"/"+id+"/amend", `{"version":2}`)
	if amended.Code != http.StatusCreated {
		t.Fatalf("amend: %d %s", amended.Code, amended.Body)
	}
	if data(t, body)["room"] != "room-1" || data(t, body)["starts_at"] != "2026-08-01T09:00" {
		t.Fatalf("draft lost the slot: %v", data(t, body))
	}

	// The draft still holds the slot: another reservation conflicts.
	if response, _ := callHeaders(t, admin, http.MethodPost, base, `{"title":"B","status":"draft",`+slot+`}`, map[string]string{"Idempotency-Key": "amend-slot-2"}); response.Code != http.StatusConflict {
		t.Fatalf("slot was not protected after amend: %d %s", response.Code, response.Body)
	}
}
