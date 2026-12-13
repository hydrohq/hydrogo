package contenttypes

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
)

const kanbanYAML = `id: tickets
label: Tickets
title_field: subject
states:
  field: status
  initial: open
  transitions:
    - {from: open, to: doing, permission: ticket.move}
    - {from: open, to: done}
    - {from: doing, to: done, permission: ticket.move}
views:
  tabs:
    - {id: mine, label: Mine, filter: "owner=@auth.id&status=open", icon: user}
    - {id: today, label: Today, filter: "created_at=@today"}
    - {id: month, label: This month, filter: "created_at=@this_month"}
  kanban:
    id: board
    label: Board
    field: status
    title_field: subject
    card_fields: [owner, due]
    columns: [open, doing, done]
fields:
  - {id: subject, label: Subject, kind: text, required: true}
  - {id: status, label: Status, kind: select, options: [open, doing, done], filterable: true}
  - {id: owner, label: Owner, kind: text}
  - {id: due, label: Due, kind: date}
`

func validBoardDefinition() Definition {
	return Definition{
		ID: "tickets", Label: "Tickets", TitleField: "subject",
		States: &collections.StateMachine{
			Field: "status", Initial: "open",
			Transitions: []collections.Transition{
				{From: "open", To: "doing", Permission: "ticket.move"},
				{From: "open", To: "done"},
				{From: "doing", To: "done", Permission: "ticket.move"},
			},
		},
		Views: &Views{
			Tabs: []ViewTab{
				{ID: "mine", Label: "Mine", Filter: "owner=@auth.id&status=open", Icon: "user"},
				{ID: "today", Label: "Today", Filter: "created_at=@today"},
			},
			Kanban: &KanbanView{
				ID: "board", Label: "Board", Field: "status", TitleField: "subject",
				CardFields: []string{"owner", "due"}, Columns: []string{"open", "doing", "done"},
			},
		},
		Fields: []Field{
			{ID: "subject", Label: "Subject", Kind: "text", Required: true},
			{ID: "status", Label: "Status", Kind: "select", Options: []string{"open", "doing", "done"}, Filterable: true},
			{ID: "owner", Label: "Owner", Kind: "text"},
			{ID: "due", Label: "Due", Kind: "date"},
		},
	}
}

func TestViewsAreValidated(t *testing.T) {
	if err := validBoardDefinition().Validate(); err != nil {
		t.Fatalf("valid board rejected: %v", err)
	}
	tabs := func(count int) []ViewTab {
		result := make([]ViewTab, count)
		for index := range result {
			result[index] = ViewTab{ID: fmt.Sprintf("tab_%d", index), Label: fmt.Sprintf("Tab %d", index), Filter: "status=open"}
		}
		return result
	}
	cases := []struct {
		name   string
		mutate func(*Definition)
	}{
		{"empty views", func(d *Definition) { d.Views = &Views{} }},
		{"tab without id", func(d *Definition) { d.Views.Tabs[0].ID = "Mine" }},
		{"tab without label", func(d *Definition) { d.Views.Tabs[0].Label = " " }},
		{"tab without filter", func(d *Definition) { d.Views.Tabs[0].Filter = "" }},
		{"duplicate tab id", func(d *Definition) { d.Views.Tabs[1].ID = d.Views.Tabs[0].ID }},
		{"too many tabs", func(d *Definition) { d.Views.Tabs = tabs(21) }},
		{"kanban id collides with a tab", func(d *Definition) { d.Views.Kanban.ID = "mine" }},
		{"kanban without label", func(d *Definition) { d.Views.Kanban.Label = "" }},
		{"kanban unknown field", func(d *Definition) { d.Views.Kanban.Field = "nope" }},
		{"kanban non-select field", func(d *Definition) { d.Views.Kanban.Field = "owner" }},
		{"kanban unknown title field", func(d *Definition) { d.Views.Kanban.TitleField = "nope" }},
		{"kanban unknown card field", func(d *Definition) { d.Views.Kanban.CardFields = []string{"nope"} }},
		{"kanban too many card fields", func(d *Definition) {
			fields := make([]string, 21)
			for index := range fields {
				fields[index] = "owner"
			}
			d.Views.Kanban.CardFields = fields
		}},
		{"kanban unknown column", func(d *Definition) { d.Views.Kanban.Columns = []string{"open", "archived"} }},
		{"kanban groups by another field than the state machine", func(d *Definition) {
			d.Fields = append(d.Fields, Field{ID: "priority", Label: "Priority", Kind: "select", Options: []string{"low", "high"}})
			d.Views.Kanban.Field = "priority"
			d.Views.Kanban.Columns = nil
			d.Views.Kanban.CardFields = nil
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			definition := validBoardDefinition()
			test.mutate(&definition)
			if err := definition.Validate(); err == nil {
				t.Fatalf("%s was accepted", test.name)
			}
		})
	}
}

func TestViewsLoadFromYAML(t *testing.T) {
	service, types := newServiceFor(t, kanbanYAML)
	if types[0].Views == nil || types[0].Views.Kanban == nil || len(types[0].Views.Tabs) != 3 {
		t.Fatalf("views=%+v", types[0].Views)
	}
	if _, err := service.GetSchema(t.Context(), "tickets"); err != nil {
		t.Fatal(err)
	}
}

func TestResolveViewFilterExpandsMacros(t *testing.T) {
	sunday := time.Date(2026, 12, 13, 15, 30, 0, 0, time.UTC)
	monday := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		filter  string
		subject string
		now     time.Time
		want    string
		wantErr bool
	}{
		{"today", "created_at=@today", "", sunday, "created_at=2026-12-13", false},
		{"today in UTC, not local time", "created_at=@today", "", time.Date(2026, 12, 13, 1, 0, 0, 0, time.FixedZone("EET", 3*3600)), "created_at=2026-12-12", false},
		{"this week ends on Sunday", "created_at=@this_week", "", sunday, "created_at=2026-12-07..2026-12-13", false},
		{"this week on a Monday", "created_at=@this_week", "", monday, "created_at=2026-12-07..2026-12-13", false},
		{"this month", "created_at=@this_month", "", sunday, "created_at=2026-12-01..2026-12-31", false},
		{"this month in a leap February", "created_at=@this_month", "", time.Date(2028, 2, 10, 0, 0, 0, 0, time.UTC), "created_at=2028-02-01..2028-02-29", false},
		{"auth id", "@auth.id", "ada@example.com", sunday, "ada%40example.com", false},
		{"combined", "status=open&owner=@auth.id&created_at=@today", "ada@example.com", sunday, "status=open&owner=ada%40example.com&created_at=2026-12-13", false},
		{"macro after a comma", "status=in(@today,@today)", "", sunday, "status=in(2026-12-13,2026-12-13)", false},
		{"literal address untouched", "owner=someone@example.com", "", sunday, "owner=someone@example.com", false},
		{"unknown macro", "owner=@nope", "ada@example.com", sunday, "", true},
		{"auth id without a subject", "owner=@auth.id", "", sunday, "", true},
		{"stray macro marker", "owner=@", "ada@example.com", sunday, "", true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := ResolveViewFilter(test.filter, test.subject, test.now)
			if test.wantErr {
				if err == nil {
					t.Fatalf("%q resolved to %q", test.filter, got)
				}
				return
			}
			if err != nil || got != test.want {
				t.Fatalf("got %q, %v; want %q", got, err, test.want)
			}
		})
	}
}

func TestAdminMetadataExposesRawAndResolvedViews(t *testing.T) {
	definitions := []Definition{validBoardDefinition()}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	collections := AdminCollections(definitions, false)
	if collections[0].Views == nil || collections[0].Views.Kanban == nil || len(collections[0].Views.Tabs) != 2 {
		t.Fatalf("views missing from the admin metadata: %+v", collections[0].Views)
	}

	resolved := ResolveCollectionViews(AdminCollections(definitions, false), "ada@example.com", now)
	tabs := resolved[0].Views.Tabs
	if tabs[0].Filter != "owner=@auth.id&status=open" || tabs[0].ResolvedFilter != "owner=ada%40example.com&status=open" {
		t.Fatalf("raw=%q resolved=%q", tabs[0].Filter, tabs[0].ResolvedFilter)
	}
	if tabs[1].ResolvedFilter != "created_at=2026-12-13" {
		t.Fatalf("today resolved=%q", tabs[1].ResolvedFilter)
	}
	if kanban := resolved[0].Views.Kanban; kanban.Field != "status" || len(kanban.Columns) != 3 || len(kanban.CardFields) != 2 {
		t.Fatalf("kanban=%+v", kanban)
	}

	// Without a subject the raw filter stays and resolved_filter stays hidden.
	anonymous := ResolveCollectionViews(AdminCollections(definitions, false), "", now)
	for _, tab := range anonymous[0].Views.Tabs {
		if tab.ResolvedFilter != "" {
			t.Fatalf("tab %q resolved without a subject: %q", tab.ID, tab.ResolvedFilter)
		}
	}

	// A bad macro fails closed: the raw filter is kept, nothing is resolved.
	broken := validBoardDefinition()
	broken.Views = &Views{Tabs: []ViewTab{{ID: "bad", Label: "Bad", Filter: "owner=@nope"}}}
	failed := ResolveCollectionViews(AdminCollections([]Definition{broken}, false), "ada@example.com", now)
	if tab := failed[0].Views.Tabs[0]; tab.Filter != "owner=@nope" || tab.ResolvedFilter != "" {
		t.Fatalf("bad macro resolved: %+v", tab)
	}

	// collections without views keep the field out of the JSON entirely.
	plain := Definition{ID: "plain", Label: "Plain", Fields: []Field{{ID: "title", Label: "Title", Kind: "text"}}}
	encoded, err := json.Marshal(plain.AdminCollection())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), `"views"`) {
		t.Fatalf("views leaked into plain metadata: %s", encoded)
	}
	encoded, err = json.Marshal(resolved[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"views":{"tabs"`) || !strings.Contains(string(encoded), `"resolved_filter"`) || !strings.Contains(string(encoded), `"kanban"`) {
		t.Fatalf("views metadata: %s", encoded)
	}
}

func TestKanbanMovesGoThroughTheStateEndpoint(t *testing.T) {
	service, types := newServiceFor(t, kanbanYAML)
	canMove := func(*http.Request, string) bool { return true }
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: canMove})
	base := AdminAPIPath + "/tickets"

	created, body := call(t, admin, http.MethodPost, base, `{"subject":"Broken printer"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id := data(t, body)["id"].(string)
	record := base + "/" + id

	// An allowed transition with the current version moves the card.
	moved, body := call(t, admin, http.MethodPost, record+"/state", `{"to":"doing","version":1}`)
	if moved.Code != http.StatusOK || data(t, body)["status"] != "doing" || data(t, body)["version"] != float64(2) {
		t.Fatalf("move to doing: %d %s", moved.Code, moved.Body)
	}
	moved, body = call(t, admin, http.MethodPost, record+"/state", `{"to":"done","version":2}`)
	if moved.Code != http.StatusOK || data(t, body)["status"] != "done" || data(t, body)["version"] != float64(3) {
		t.Fatalf("move to done: %d %s", moved.Code, moved.Body)
	}

	// A move from an outdated card is a conflict, not a silent overwrite.
	if stale, body := call(t, admin, http.MethodPost, record+"/state", `{"to":"doing","version":2}`); stale.Code != http.StatusConflict || body["code"] != "conflict" {
		t.Fatalf("stale move: %d %s", stale.Code, stale.Body)
	}

	// A step guarded by a permission the caller lacks is refused before the
	// record changes.
	_, otherBody := call(t, admin, http.MethodPost, base, `{"subject":"Leaking tap"}`)
	otherID := data(t, otherBody)["id"].(string)
	restricted := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	denied := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return false }})
	for name, handler := range map[string]http.Handler{"no Can hook": restricted, "permission denied": denied} {
		if response, body := call(t, handler, http.MethodPost, base+"/"+otherID+"/state", `{"to":"doing","version":1}`); response.Code != http.StatusForbidden || body["code"] != "forbidden" {
			t.Fatalf("%s: %d %s", name, response.Code, response.Body)
		}
	}
	if current, body := call(t, admin, http.MethodGet, base+"/"+otherID, ""); current.Code != http.StatusOK || data(t, body)["status"] != "open" {
		t.Fatalf("refused move changed the card: %d %s", current.Code, current.Body)
	}

	// A state the machine does not offer is rejected, not treated as a column.
	if invalid, _ := call(t, admin, http.MethodPost, base+"/"+otherID+"/state", `{"to":"archived","version":1}`); invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown state: %d", invalid.Code)
	}
}

func TestConcurrentKanbanMovesOnlyOneWins(t *testing.T) {
	const raceYAML = `id: cards
label: Cards
title_field: title
states:
  field: stage
  initial: inbox
  transitions:
    - {from: inbox, to: s1}
    - {from: inbox, to: s2}
    - {from: inbox, to: s3}
    - {from: inbox, to: s4}
    - {from: inbox, to: s5}
    - {from: inbox, to: s6}
    - {from: inbox, to: s7}
    - {from: inbox, to: s8}
views:
  kanban:
    id: board
    label: Board
    field: stage
    title_field: title
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: stage, label: Stage, kind: select, options: [inbox, s1, s2, s3, s4, s5, s6, s7, s8], filterable: true}
`
	service, types := newServiceFor(t, raceYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	base := AdminAPIPath + "/cards"
	created, body := call(t, admin, http.MethodPost, base, `{"title":"Race"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	record := base + "/" + data(t, body)["id"].(string)

	targets := []string{"s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8"}
	codes := make([]int, len(targets))
	statuses := make([]string, len(targets))
	var wg sync.WaitGroup
	for index, target := range targets {
		wg.Add(1)
		go func(index int, target string) {
			defer wg.Done()
			response, body := call(t, admin, http.MethodPost, record+"/state", fmt.Sprintf(`{"to":%q,"version":1}`, target))
			codes[index] = response.Code
			if record, ok := body["data"].(map[string]any); ok {
				statuses[index], _ = record["stage"].(string)
			}
		}(index, target)
	}
	wg.Wait()

	winners := 0
	winner := ""
	for index, code := range codes {
		switch code {
		case http.StatusOK:
			winners++
			winner = statuses[index]
		case http.StatusConflict:
		default:
			t.Fatalf("move %q returned %d; want 200 or 409", targets[index], code)
		}
	}
	if winners != 1 || winner == "" {
		t.Fatalf("winners=%d codes=%v", winners, codes)
	}
	current, body := call(t, admin, http.MethodGet, record, "")
	if current.Code != http.StatusOK || data(t, body)["stage"] != winner || data(t, body)["version"] != float64(2) {
		t.Fatalf("stored card is not the winner (%q): %d %s", winner, current.Code, current.Body)
	}
}

func TestViewTabFiltersAreParsedStrictly(t *testing.T) {
	definition := validBoardDefinition()
	cases := []struct {
		name       string
		filter     string
		conditions int
		system     bool
		sortField  string
		wantErr    bool
	}{
		{name: "equality", filter: "status=open", conditions: 1},
		{name: "macro and equality", filter: "owner=@auth.id&status=open", conditions: 2},
		{name: "system date", filter: "created_at=@today", system: true},
		{name: "system range", filter: "created_at=@this_week", system: true},
		{name: "in shorthand", filter: "status=in(open,doing)", conditions: 1},
		{name: "range shorthand", filter: "status=open..done", conditions: 2},
		{name: "bracket filter", filter: "filter[status]=open", conditions: 1},
		{name: "bracket operator", filter: "filter[status][in]=open,doing", conditions: 1},
		{name: "null operator", filter: "filter[owner][null]=true", conditions: 1},
		{name: "sort", filter: "status=open&sort=-due", conditions: 1, sortField: "due"},
		{name: "search", filter: "search=printer", conditions: 0},
		{name: "spaces around the operator", filter: "status == open", wantErr: true},
		{name: "repeated key", filter: "status=open&status=doing", wantErr: true},
		{name: "unknown macro", filter: "owner=@nope", wantErr: true},
		{name: "stray macro", filter: "owner=@", wantErr: true},
		{name: "unknown field", filter: "nope=1", wantErr: true},
		{name: "unknown bracket operator", filter: "filter[status][wat]=open", wantErr: true},
		{name: "unterminated bracket", filter: "filter[status=x", wantErr: true},
		{name: "empty bracket", filter: "filter[=x", wantErr: true},
		{name: "unsupported key", filter: "limit=10", wantErr: true},
		{name: "paging key", filter: "offset=5", wantErr: true},
		{name: "cursor key", filter: "after=abc", wantErr: true},
		{name: "empty in list", filter: "status=in()", wantErr: true},
		{name: "empty in value", filter: "status=in(open,)", wantErr: true},
		{name: "unterminated in list", filter: "status=in(open", wantErr: true},
		{name: "open range", filter: "status=..done", wantErr: true},
		{name: "malformed range", filter: "status=a..b..c", wantErr: true},
		{name: "empty value", filter: "status=", wantErr: true},
		{name: "unknown sort field", filter: "sort=nope", wantErr: true},
		{name: "too long", filter: "status=" + strings.Repeat("a", maxViewFilterLength), wantErr: true},
		{name: "too many conditions", filter: manyViewConditions(33), wantErr: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			plan, err := parseViewFilter(definition, test.filter)
			if test.wantErr {
				if err == nil {
					t.Fatalf("%q was accepted: %+v", test.filter, plan)
				}
				return
			}
			if err != nil {
				t.Fatalf("%q: %v", test.filter, err)
			}
			if len(plan.Conditions) != test.conditions || plan.System != test.system || plan.SortField != test.sortField {
				t.Fatalf("%q: conditions=%+v system=%v sort=%q", test.filter, plan.Conditions, plan.System, plan.SortField)
			}
		})
	}
}

// manyViewConditions builds a filter with more keys than a tab may carry; the
// fields and operators are structurally valid, so only the bound can reject it.
func manyViewConditions(count int) string {
	parts := make([]string, 0, count)
	for _, field := range []string{"subject", "status", "owner", "due"} {
		for _, op := range []string{"eq", "ne", "gt", "gte", "lt", "lte", "in", "null"} {
			parts = append(parts, fmt.Sprintf("filter[%s][%s]=x", field, op))
		}
	}
	parts = append(parts, "sort=subject")
	return strings.Join(parts, "&")
}

func TestViewsRejectMalformedTabFiltersAtLoad(t *testing.T) {
	for name, filter := range map[string]string{
		"malformed operator": "status == open",
		"repeated key":       "status=open&status=doing",
		"unknown field":      "nope=1",
		"unknown macro":      "owner=@nope",
	} {
		t.Run(name, func(t *testing.T) {
			definition := validBoardDefinition()
			definition.Views.Tabs[0].Filter = filter
			err := definition.Validate()
			if err == nil || !errors.Is(err, ErrInvalidDefinition) {
				t.Fatalf("%q: %v", filter, err)
			}
		})
	}
	// The documented macros still load.
	if err := validBoardDefinition().Validate(); err != nil {
		t.Fatalf("valid tabs rejected: %v", err)
	}
}

func TestKanbanNeedsAStateMachineOrVersioning(t *testing.T) {
	plain := validBoardDefinition()
	plain.States = nil
	err := plain.Validate()
	if err == nil || !errors.Is(err, ErrInvalidDefinition) {
		t.Fatalf("a kanban over a plain select was accepted: %v", err)
	}

	versioned := validBoardDefinition()
	versioned.States = nil
	versioned.RequireVersion = true
	if err := versioned.Validate(); err != nil {
		t.Fatalf("a versioned kanban over a plain select was rejected: %v", err)
	}

	if err := validBoardDefinition().Validate(); err != nil {
		t.Fatalf("a states-backed kanban was rejected: %v", err)
	}

	// The same rule applies when the board is loaded from YAML.
	const plainBoard = `id: tickets
label: Tickets
title_field: subject
views:
  kanban: {id: board, label: Board, field: status, title_field: subject}
fields:
  - {id: subject, label: Subject, kind: text, required: true}
  - {id: status, label: Status, kind: select, options: [open, doing]}
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tickets.yaml"), []byte(plainBoard), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(dir); err == nil {
		t.Fatal("a stateless kanban was loaded")
	}
}
