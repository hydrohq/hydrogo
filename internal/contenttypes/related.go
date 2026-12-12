package contenttypes

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// RelatedList declares a backlink tab on a record: the records of another type
// whose relation field points at this one.
//
//	related_lists:
//	  - {id: invoices, label: Invoices, collection: invoices, field: customer}
//
// The child type must declare `field` as a single relation to this type. The
// endpoint reuses the child type's list query, so sorting, filters, field
// permissions, tenant scope and row access apply exactly as on its own screen.
type RelatedList struct {
	ID         string `json:"id" yaml:"id"`
	Label      string `json:"label" yaml:"label"`
	Collection string `json:"collection" yaml:"collection"`
	Field      string `json:"field" yaml:"field"`
}

const maxRelatedLists = 20

// validateRelatedLists checks the shape of the declared backlinks.
func (d Definition) validateRelatedLists() error {
	if len(d.RelatedLists) > maxRelatedLists {
		return fmt.Errorf("%w: a type may declare at most %d related lists", ErrInvalidDefinition, maxRelatedLists)
	}
	seen := make(map[string]bool, len(d.RelatedLists))
	for _, list := range d.RelatedLists {
		if !identifier.MatchString(list.ID) || strings.TrimSpace(list.Label) == "" || len(list.Label) > 128 || !identifier.MatchString(list.Collection) || !identifier.MatchString(list.Field) {
			return fmt.Errorf("%w: related list %q is malformed", ErrInvalidDefinition, list.ID)
		}
		if seen[list.ID] {
			return fmt.Errorf("%w: related list %q is declared twice", ErrInvalidDefinition, list.ID)
		}
		seen[list.ID] = true
	}
	return nil
}

// checkRelatedLists resolves every related list against the loaded types.
func checkRelatedLists(definitions []Definition) error {
	byID := make(map[string]Definition, len(definitions))
	for _, definition := range definitions {
		byID[definition.ID] = definition
	}
	for _, parent := range definitions {
		for _, list := range parent.RelatedLists {
			child, ok := byID[list.Collection]
			if !ok {
				return fmt.Errorf("%w: related list %q of %q names unknown type %q", ErrInvalidDefinition, list.ID, parent.ID, list.Collection)
			}
			field, found := fieldByID(child, list.Field)
			if !found || field.Kind != "relation" || field.Many || field.To != parent.ID {
				return fmt.Errorf("%w: related list %q of %q needs a single relation field %q on %q pointing back", ErrInvalidDefinition, list.ID, parent.ID, list.Field, child.ID)
			}
		}
	}
	return nil
}

// backlinks returns the parent's related lists: the declared ones first, then
// one for every single relation field of another type that points here, so a
// relation yields a tab without extra configuration.
func (a AdminAPI) backlinks(parent Definition) []RelatedList {
	lists := append([]RelatedList(nil), parent.RelatedLists...)
	used := make(map[string]bool, len(lists))
	covered := make(map[[2]string]bool, len(lists))
	for _, list := range lists {
		used[list.ID] = true
		covered[[2]string{list.Collection, list.Field}] = true
	}
	for _, child := range a.types() {
		if child.ID == parent.ID {
			continue
		}
		for _, field := range child.Fields {
			if field.Kind != "relation" || field.Many || field.To != parent.ID {
				continue
			}
			if covered[[2]string{child.ID, field.ID}] {
				continue
			}
			id := child.ID
			if used[id] {
				id = child.ID + "_" + field.ID
			}
			used[id] = true
			covered[[2]string{child.ID, field.ID}] = true
			label := child.Label
			if label == "" {
				label = child.ID
			}
			lists = append(lists, RelatedList{ID: id, Label: label, Collection: child.ID, Field: field.ID})
		}
	}
	return lists
}

// relatedList finds a declared or derived backlink.
func (a AdminAPI) relatedList(parent Definition, id string) (RelatedList, bool) {
	for _, list := range a.backlinks(parent) {
		if list.ID == id {
			return list, true
		}
	}
	return RelatedList{}, false
}

// related answers the tabs of a record: every declared backlink with a live
// count the caller is allowed to see.
//
//	GET /api/v1/admin/content/{type}/{id}/related
func (a AdminAPI) related(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if _, err := a.Service.GetRecord(r.Context(), definition.ID, id); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	lists := a.backlinks(definition)
	tabs := make([]map[string]any, 0, len(lists))
	for _, list := range lists {
		count, ok := a.relatedCount(r, list, definition.ID, id)
		if !ok {
			continue
		}
		tabs = append(tabs, map[string]any{
			"id": list.ID, "label": list.Label, "collection": list.Collection, "field": list.Field, "count": count,
		})
	}
	api.WriteData(w, http.StatusOK, tabs, nil)
}

// relatedCount counts the child records pointing at the parent, or reports
// false when the caller may not read the child type.
func (a AdminAPI) relatedCount(r *http.Request, list RelatedList, parentType, parentID string) (int64, bool) {
	child, ok := definitionByID(a.types(), list.Collection)
	if !ok || !a.allowed(r, child, true, false) {
		return 0, false
	}
	query, ok := a.relatedQuery(r, child, list.Field, parentID)
	if !ok {
		return 0, false
	}
	rows, err := a.Service.AggregateRecords(r.Context(), child.ID, collections.AggregateQuery{
		Where:      query.Where,
		Aggregates: []collections.AggregateSpec{{Func: collections.AggCount, Alias: "count"}},
	})
	if err != nil || len(rows) == 0 {
		return 0, true
	}
	return countValue(rows[0]["count"]), true
}

// relatedQuery builds the child query: the backlink filter plus the caller's
// row access and the list query's own filters and sorting.
func (a AdminAPI) relatedQuery(r *http.Request, child Definition, fieldID, parentID string) (collections.Query, bool) {
	values := url.Values{}
	for key, list := range r.URL.Query() {
		values[key] = list
	}
	for key := range values {
		if strings.HasPrefix(key, "filter[") {
			delete(values, key)
		}
	}
	query, err := parsePublicQuery(values, child)
	if err != nil {
		return collections.Query{}, false
	}
	// The backlink filter is imposed by the server, so the child's relation
	// field does not need filterable: true just to power a tab.
	query.Where = append(query.Where, collections.Condition{Field: fieldID, Op: collections.Equals, Value: parentID, Typed: parentID, Kind: collections.Relation})
	if err := a.checkFilters(r, child, query); err != nil {
		return collections.Query{}, false
	}
	if subject, restricted := a.restriction(r, child); restricted {
		if subject == "" {
			return collections.Query{}, false
		}
		query.Where = append(query.Where, collections.Condition{Field: child.Access.Owner, Op: collections.Equals, Value: subject, Typed: subject, Kind: collections.Text})
	}
	return query, true
}

// relatedRecords lists one backlink tab.
//
//	GET /api/v1/admin/content/{type}/{id}/related/{list}?limit=&offset=&sort=
func (a AdminAPI) relatedRecords(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	list, found := a.relatedList(definition, r.PathValue("list"))
	if !found {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	child, found := definitionByID(a.types(), list.Collection)
	if !found {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	if !a.allowed(r, child, true, false) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	id := r.PathValue("id")
	if _, err := a.Service.GetRecord(r.Context(), definition.ID, id); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	query, ok := a.relatedQuery(r, child, list.Field, id)
	if !ok {
		api.WriteError(w, r, http.StatusBadRequest, "invalid list query", nil)
		return
	}
	if query.Limit < 1 {
		query.Limit = 25
	}
	if query.Limit > 100 || query.Offset < 0 || query.Offset > collections.MaxListOffset {
		api.WriteError(w, r, http.StatusBadRequest, "invalid list query", nil)
		return
	}
	records, hasMore, err := a.page(r, child.ID, query)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	items := make([]map[string]any, 0, len(records))
	for _, record := range records {
		items = append(items, a.present(r, child.ID, Flatten(record)))
	}
	api.WriteData(w, http.StatusOK, items, map[string]any{"has_more": hasMore})
}

// countValue reads an aggregate count that arrives as int64 or float64.
func countValue(value any) int64 {
	switch number := value.(type) {
	case int64:
		return number
	case int:
		return int64(number)
	case float64:
		return int64(number)
	case string:
		if parsed, err := strconv.ParseInt(number, 10, 64); err == nil {
			return parsed
		}
	}
	return 0
}
