package contenttypes

import (
	"net/http"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// ViewCountsPath is appended to a type's admin path: the record counts of the
// saved filter tabs and of the Kanban columns.
const ViewCountsPath = "/views/counts"

// viewTabCount is how many records one saved tab matches.
type viewTabCount struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

// viewKanbanCount is how many records sit in one Kanban column.
type viewKanbanCount struct {
	Column string `json:"column"`
	Count  int    `json:"count"`
}

// viewCounts is the body of the counts endpoint; kanban is omitted when the
// type has no (readable) board.
type viewCounts struct {
	Tabs   []viewTabCount    `json:"tabs"`
	Kanban []viewKanbanCount `json:"kanban,omitempty"`
}

// viewCounts answers the badge numbers of the saved tabs and the Kanban
// columns in one query per record type: every filter is counted by the same
// conditional aggregation, under the caller's tenant scope, owner restriction
// and field permissions. A tab whose filter cannot be resolved for the caller,
// or that reads a field they may not read, is left out rather than counted.
//
//	GET /api/v1/admin/content/{type}/views/counts
//	{"tabs":[{"id":"mine","count":3}],"kanban":[{"column":"open","count":2}]}
func (a AdminAPI) viewCounts(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	if subject, restricted := a.restriction(r, definition); restricted && subject == "" {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	counts, err := a.countViews(r, definition)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	api.WriteData(w, http.StatusOK, counts, nil)
}

// countViews builds one condition group per countable tab and per readable
// Kanban column, then asks for every count at once.
func (a AdminAPI) countViews(r *http.Request, definition Definition) (viewCounts, error) {
	counts := viewCounts{Tabs: []viewTabCount{}}
	if definition.Views == nil {
		return counts, nil
	}
	schema, err := a.Service.GetSchema(r.Context(), definition.ID)
	if err != nil {
		return counts, err
	}
	subject := ""
	if a.Subject != nil {
		subject = a.Subject(r)
	}
	hidden := map[string]bool{}
	for _, field := range a.hiddenFields(r, definition) {
		hidden[field.ID] = true
	}
	now := time.Now().UTC()
	groups := make([]collections.MatchCountGroup, 0, len(definition.Views.Tabs)+1)
	tabIDs := make([]string, 0, len(definition.Views.Tabs))
	for _, tab := range definition.Views.Tabs {
		resolved, err := ResolveViewFilter(tab.Filter, subject, now)
		if err != nil {
			continue
		}
		plan, err := parseViewFilter(definition, resolved)
		if err != nil || plan.System || len(plan.Conditions) == 0 || plan.references(hidden) {
			continue
		}
		// The macros are expanded now, so the values can be checked against
		// the field kinds the way a list query would.
		if _, err := schema.ValidateQuery(collections.Query{Limit: 1, Where: plan.Conditions}); err != nil {
			continue
		}
		groups = append(groups, collections.MatchCountGroup{Where: plan.Conditions})
		tabIDs = append(tabIDs, tab.ID)
	}
	columns := []string{}
	if kanban := definition.Views.Kanban; kanban != nil && !hidden[kanban.Field] {
		columns = kanban.Columns
		if len(columns) == 0 {
			if field, found := fieldByID(definition, kanban.Field); found {
				columns = field.Options
			}
		}
		for _, column := range columns {
			groups = append(groups, collections.MatchCountGroup{Where: []collections.Condition{{Field: kanban.Field, Op: collections.Equals, Value: column}}})
		}
	}
	if len(groups) == 0 {
		return counts, nil
	}
	base := collections.Query{Limit: 1}
	if owner, restricted := a.restriction(r, definition); restricted {
		base.Where = append(base.Where, collections.Condition{Field: definition.Access.Owner, Op: collections.Equals, Value: owner})
	}
	numbers, err := a.Service.CountMatches(r.Context(), definition.ID, base, groups)
	if err != nil {
		return counts, err
	}
	for index, id := range tabIDs {
		counts.Tabs = append(counts.Tabs, viewTabCount{ID: id, Count: numbers[index]})
	}
	if len(columns) > 0 {
		offset := len(tabIDs)
		for index, column := range columns {
			counts.Kanban = append(counts.Kanban, viewKanbanCount{Column: column, Count: numbers[offset+index]})
		}
	}
	return counts, nil
}
