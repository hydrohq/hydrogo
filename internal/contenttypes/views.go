package contenttypes

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// Views declares how the admin lists a type's records: saved filter tabs and
// an optional Kanban board. They are presentation only; a tab is a list query
// the client runs and a Kanban card move goes through the type's state
// endpoint (POST /api/v1/admin/content/{type}/{id}/state), so access control,
// the state machine and the expectedVersion check still apply.
//
//	views:
//	  tabs:
//	    - {id: mine, label: Mine, filter: "owner=@auth.id&status=open", icon: user}
//	    - {id: today, label: Today, filter: "created_at=@today"}
//	  kanban:
//	    id: board
//	    label: Board
//	    field: status                 # a select field, or the states.field
//	    title_field: subject
//	    card_fields: [owner, due]
//	    columns: [open, doing, done]  # optional, a subset of the field options
type Views struct {
	Tabs     []ViewTab     `json:"tabs,omitempty" yaml:"tabs,omitempty"`
	Kanban   *KanbanView   `json:"kanban,omitempty" yaml:"kanban,omitempty"`
	Calendar *CalendarView `json:"calendar,omitempty" yaml:"calendar,omitempty"`
}

// ViewTab is one saved list filter. Filter is a query-string fragment, for
// example "status=open&owner=@auth.id"; the supported macros are @auth.id,
// @today, @this_week and @this_month (see ResolveViewFilter). It is parsed and
// validated when the type loads, and counted server-side for the tab badges
// (see AdminAPI.viewCounts), but the list itself still runs it as a query.
type ViewTab struct {
	ID     string            `json:"id" yaml:"id"`
	Label  string            `json:"label" yaml:"label"`
	Labels map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Filter string            `json:"filter" yaml:"filter"`
	Icon   string            `json:"icon,omitempty" yaml:"icon,omitempty"`
}

// KanbanView groups a type's records by one select field (or its state field).
// TitleField is the card heading, CardFields the extra values shown on a card
// and Columns the order of the board; an empty Columns shows the field's
// options in their declared order.
type KanbanView struct {
	ID         string            `json:"id" yaml:"id"`
	Label      string            `json:"label" yaml:"label"`
	Labels     map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Field      string            `json:"field" yaml:"field"`
	TitleField string            `json:"title_field,omitempty" yaml:"title_field,omitempty"`
	CardFields []string          `json:"card_fields,omitempty" yaml:"card_fields,omitempty"`
	Columns    []string          `json:"columns,omitempty" yaml:"columns,omitempty"`
}

const (
	maxViewTabs   = 20
	maxCardFields = 20
	// maxViewFilterLength bounds one tab's raw filter. A saved filter is
	// admin-authored and short; the ceiling only stops a typo or abuse from
	// turning into an unbounded list query.
	maxViewFilterLength = 2048
	// maxViewFilterConditions bounds the number of filter keys of one tab.
	maxViewFilterConditions = 32
)

// viewFilterProbe is a fixed subject and clock for the load-time macro check;
// @auth.id only has to be present for a filter to be structurally valid.
var (
	viewFilterProbeSubject = "view-filter@validation.invalid"
	viewFilterProbeTime    = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
)

// viewFilter is a tab filter parsed into the conditions a list query would
// run. Values may still hold a macro (@today and friends); they are expanded
// for a caller before the filter is evaluated (see ResolveViewFilter).
type viewFilter struct {
	Conditions []collections.Condition
	// SortField is the field a sort= clause orders by, if any.
	SortField string
	// System marks a filter that reads created_at/updated_at, which the list
	// API cannot filter server-side: such a tab has no countable equivalent.
	System bool
}

// fields lists the declared fields the filter reads.
func (f viewFilter) fields() []string {
	fields := make([]string, 0, len(f.Conditions)+1)
	for _, condition := range f.Conditions {
		fields = append(fields, condition.Field)
	}
	if f.SortField != "" && !isSystemDateField(f.SortField) {
		fields = append(fields, f.SortField)
	}
	return fields
}

// references reports whether the filter reads any of the given fields.
func (f viewFilter) references(fields map[string]bool) bool {
	for _, id := range f.fields() {
		if fields[id] {
			return true
		}
	}
	return false
}

func isSystemDateField(id string) bool {
	return id == collections.SortCreatedAt || id == collections.SortUpdatedAt
}

// viewFilterField reports whether id names a field a tab filter may read. A
// drafts type has a status field the definition does not declare.
func viewFilterField(definition Definition, id string) bool {
	if _, found := fieldByID(definition, id); found {
		return true
	}
	return definition.Drafts && id == StatusField
}

// parseViewFilter reads a tab filter with a strict query-string parser and
// turns it into list conditions. Only the syntax the list API itself accepts is
// allowed: filter[field]=value, filter[field][op]=value, the field=value,
// field=in(a,b) and field=from..to shorthands, and the list's sort, search and
// drafts status parameters. Anything else (a malformed operator such as
// "status == open", a repeated key, a paging parameter, an unknown field) is
// an error, so a broken tab never silently widens the list.
func parseViewFilter(definition Definition, filter string) (viewFilter, error) {
	if len(filter) > maxViewFilterLength {
		return viewFilter{}, fmt.Errorf("filter is %d bytes; at most %d are allowed", len(filter), maxViewFilterLength)
	}
	// Only the known macros may appear in a value position. They are expanded
	// for a caller before the filter is used; this check only rejects typos.
	if _, err := ResolveViewFilter(filter, viewFilterProbeSubject, viewFilterProbeTime); err != nil {
		return viewFilter{}, err
	}
	values, err := url.ParseQuery(filter)
	if err != nil {
		return viewFilter{}, fmt.Errorf("filter %q is not a query string: %v", filter, err)
	}
	if len(values) == 0 {
		return viewFilter{}, fmt.Errorf("filter %q has no conditions", filter)
	}
	if len(values) > maxViewFilterConditions {
		return viewFilter{}, fmt.Errorf("filter has %d conditions; at most %d are allowed", len(values), maxViewFilterConditions)
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := viewFilter{}
	for _, key := range keys {
		entries := values[key]
		if len(entries) != 1 {
			return viewFilter{}, fmt.Errorf("filter repeats %q", key)
		}
		value := strings.TrimSpace(entries[0])
		if value == "" {
			return viewFilter{}, fmt.Errorf("filter %q has no value", key)
		}
		if len(value) > collections.MaxQueryValueBytes {
			return viewFilter{}, fmt.Errorf("filter %q has a value longer than %d bytes", key, collections.MaxQueryValueBytes)
		}
		switch {
		case key == "sort":
			field := strings.TrimPrefix(strings.TrimPrefix(value, "-"), "+")
			if !identifier.MatchString(field) {
				return viewFilter{}, fmt.Errorf("sort %q is not a field", value)
			}
			if !isSystemDateField(field) && !viewFilterField(definition, field) {
				return viewFilter{}, fmt.Errorf("sort names unknown field %q", field)
			}
			result.SortField = field
		case key == "search":
			// The list API searches its searchable fields; no field to name.
		case key == "status" && definition.Drafts:
			if value != StatusDraft && value != StatusPublished {
				return viewFilter{}, fmt.Errorf("status %q is not draft or published", value)
			}
			result.Conditions = append(result.Conditions, collections.Condition{Field: StatusField, Op: collections.Equals, Value: value})
		case strings.HasPrefix(key, "filter[") && strings.HasSuffix(key, "]"):
			field, op, err := parseFilterKey(key)
			if err != nil {
				return viewFilter{}, err
			}
			if !viewFilterField(definition, field) {
				return viewFilter{}, fmt.Errorf("filter names unknown field %q", field)
			}
			result.Conditions = append(result.Conditions, collections.Condition{Field: field, Op: op, Value: value})
		case identifier.MatchString(key):
			if isSystemDateField(key) {
				// The list API has no filter for the record columns.
				result.System = true
				continue
			}
			if !viewFilterField(definition, key) {
				return viewFilter{}, fmt.Errorf("filter names unknown field %q", key)
			}
			conditions, err := viewFilterValue(key, value)
			if err != nil {
				return viewFilter{}, err
			}
			result.Conditions = append(result.Conditions, conditions...)
		default:
			return viewFilter{}, fmt.Errorf("filter uses unsupported key %q", key)
		}
	}
	if len(result.Conditions) > maxViewFilterConditions {
		return viewFilter{}, fmt.Errorf("filter has %d conditions; at most %d are allowed", len(result.Conditions), maxViewFilterConditions)
	}
	return result, nil
}

// viewFilterValue reads one field's value in the tab shorthand: in(a,b) is an
// IN list and from..to an inclusive range; anything else is equality.
func viewFilterValue(field, value string) ([]collections.Condition, error) {
	if strings.HasPrefix(value, "in(") {
		if !strings.HasSuffix(value, ")") || strings.Count(value, "(") != 1 || strings.Count(value, ")") != 1 {
			return nil, fmt.Errorf("filter %q has a malformed in(...) list", field)
		}
		parts := strings.Split(value[len("in("):len(value)-1], ",")
		if len(parts) > collections.MaxInValues {
			return nil, fmt.Errorf("filter %q lists more than %d values", field, collections.MaxInValues)
		}
		clean := make([]string, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" || strings.ContainsAny(part, "()") {
				return nil, fmt.Errorf("filter %q has an empty in(...) value", field)
			}
			clean = append(clean, part)
		}
		if len(clean) == 0 {
			return nil, fmt.Errorf("filter %q has an empty in(...) list", field)
		}
		return []collections.Condition{{Field: field, Op: collections.In, Value: strings.Join(clean, ",")}}, nil
	}
	if strings.Contains(value, "..") {
		parts := strings.Split(value, "..")
		if len(parts) != 2 {
			return nil, fmt.Errorf("filter %q has a malformed range", field)
		}
		from, to := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if from == "" || to == "" {
			return nil, fmt.Errorf("filter %q has an open range", field)
		}
		return []collections.Condition{
			{Field: field, Op: collections.GreaterOrEqual, Value: from},
			{Field: field, Op: collections.LessOrEqual, Value: to},
		}, nil
	}
	if strings.ContainsAny(value, "()") {
		return nil, fmt.Errorf("filter %q has a malformed value", field)
	}
	return []collections.Condition{{Field: field, Op: collections.Equals, Value: value}}, nil
}

// validateViews checks the type's views against its fields.
func (d Definition) validateViews(schema collections.Schema) error {
	if d.Views == nil {
		return nil
	}
	if len(d.Views.Tabs) == 0 && d.Views.Kanban == nil && d.Views.Calendar == nil {
		return fmt.Errorf("%w: views needs at least one tab, a kanban or a calendar", ErrInvalidDefinition)
	}
	if len(d.Views.Tabs) > maxViewTabs {
		return fmt.Errorf("%w: views has %d tabs; at most %d are allowed", ErrInvalidDefinition, len(d.Views.Tabs), maxViewTabs)
	}
	seen := make(map[string]bool, len(d.Views.Tabs)+1)
	for _, tab := range d.Views.Tabs {
		if !identifier.MatchString(tab.ID) {
			return fmt.Errorf("%w: view tab id %q must be lowercase letters, digits and underscores", ErrInvalidDefinition, tab.ID)
		}
		if seen[tab.ID] {
			return fmt.Errorf("%w: view id %q is declared twice", ErrInvalidDefinition, tab.ID)
		}
		seen[tab.ID] = true
		if strings.TrimSpace(tab.Label) == "" {
			return fmt.Errorf("%w: view tab %q needs a label", ErrInvalidDefinition, tab.ID)
		}
		if strings.TrimSpace(tab.Filter) == "" {
			return fmt.Errorf("%w: view tab %q needs a filter", ErrInvalidDefinition, tab.ID)
		}
		if err := validateViewTabFilter(d, tab.Filter); err != nil {
			return fmt.Errorf("%w: view tab %q: %v", ErrInvalidDefinition, tab.ID, err)
		}
	}
	kanban := d.Views.Kanban
	if kanban == nil {
		return nil
	}
	if !identifier.MatchString(kanban.ID) {
		return fmt.Errorf("%w: kanban id %q must be lowercase letters, digits and underscores", ErrInvalidDefinition, kanban.ID)
	}
	if seen[kanban.ID] {
		return fmt.Errorf("%w: view id %q is declared twice", ErrInvalidDefinition, kanban.ID)
	}
	if strings.TrimSpace(kanban.Label) == "" {
		return fmt.Errorf("%w: kanban %q needs a label", ErrInvalidDefinition, kanban.ID)
	}
	group, found := schemaField(schema, kanban.Field)
	if !found || (group.Kind != collections.Select && (d.States == nil || kanban.Field != d.States.Field)) {
		return fmt.Errorf("%w: kanban %q groups by %q, which is not a select field", ErrInvalidDefinition, kanban.ID, kanban.Field)
	}
	if d.States != nil && kanban.Field != d.States.Field {
		return fmt.Errorf("%w: kanban %q groups by %q but the state machine uses %q", ErrInvalidDefinition, kanban.ID, kanban.Field, d.States.Field)
	}
	// A board moves cards through the state endpoint. Without a state machine
	// such a move has nowhere to go, and without require_version an edit is
	// last-write-wins: refuse the board instead of shipping both a 404 route
	// and no CAS.
	if d.States == nil && !d.RequireVersion {
		return fmt.Errorf("%w: kanban %q groups by %q, which has no state machine; declare states or set require_version: true", ErrInvalidDefinition, kanban.ID, kanban.Field)
	}
	if kanban.TitleField != "" {
		if _, found := schemaField(schema, kanban.TitleField); !found {
			return fmt.Errorf("%w: kanban %q title_field %q does not exist", ErrInvalidDefinition, kanban.ID, kanban.TitleField)
		}
	}
	if len(kanban.CardFields) > maxCardFields {
		return fmt.Errorf("%w: kanban %q has %d card fields; at most %d are allowed", ErrInvalidDefinition, kanban.ID, len(kanban.CardFields), maxCardFields)
	}
	for _, id := range kanban.CardFields {
		if _, found := schemaField(schema, id); !found {
			return fmt.Errorf("%w: kanban %q card_field %q does not exist", ErrInvalidDefinition, kanban.ID, id)
		}
	}
	columns := make(map[string]bool, len(group.Options))
	for _, option := range group.Options {
		columns[option] = true
	}
	for _, column := range kanban.Columns {
		if !columns[column] {
			return fmt.Errorf("%w: kanban %q column %q is not an option of %q", ErrInvalidDefinition, kanban.ID, column, kanban.Field)
		}
	}
	return nil
}

// validateViewTabFilter rejects a tab filter that the list API would not
// accept: an unknown macro, a malformed or repeated key, or an unsupported
// field. Value kinds are checked once the macros are expanded for a caller,
// because @today is not a date literal to the schema.
func validateViewTabFilter(definition Definition, filter string) error {
	_, err := parseViewFilter(definition, filter)
	return err
}

// viewMacro matches a macro token; only value positions (see macroPosition)
// are expanded so a literal address such as owner=someone@example.com stays
// untouched.
var viewMacro = regexp.MustCompile(`@[A-Za-z_][A-Za-z0-9_.]*`)

// macroPosition reports whether the byte at index starts a query value, where
// a macro may appear: the beginning of the filter or after =, &, ,, ( or [.
func macroPosition(filter string, index int) bool {
	if index == 0 {
		return true
	}
	switch filter[index-1] {
	case '=', '&', ',', '(', '[':
		return true
	default:
		return false
	}
}

// ResolveViewFilter expands the macros of a tab filter for one caller: @auth.id
// becomes the URL-escaped subject, @today the UTC date, @this_week
// "monday..sunday" and @this_month "first..last" of the UTC month (inclusive
// ISO dates, a client split on ".." applies gte/lte). An empty subject fails
// @auth.id, and any other @ macro in a value position is an error, so a typo
// never silently widens a list query.
func ResolveViewFilter(filter, subject string, now time.Time) (string, error) {
	matches := viewMacro.FindAllStringIndex(filter, -1)
	macro := make(map[int]bool, len(matches))
	for _, match := range matches {
		if macroPosition(filter, match[0]) {
			macro[match[0]] = true
		}
	}
	var resolved strings.Builder
	resolved.Grow(len(filter) + 16)
	last := 0
	for _, match := range matches {
		if !macro[match[0]] {
			continue
		}
		value, err := expandViewMacro(filter[match[0]:match[1]], subject, now)
		if err != nil {
			return "", err
		}
		resolved.WriteString(filter[last:match[0]])
		resolved.WriteString(value)
		last = match[1]
	}
	resolved.WriteString(filter[last:])
	for index := 0; index < len(filter); index++ {
		if filter[index] == '@' && macroPosition(filter, index) && !macro[index] {
			return "", fmt.Errorf("view filter %q uses an unknown macro at %q", filter, filter[index:])
		}
	}
	return resolved.String(), nil
}

func expandViewMacro(token, subject string, now time.Time) (string, error) {
	switch token {
	case "@auth.id":
		if strings.TrimSpace(subject) == "" {
			return "", fmt.Errorf("view filter macro @auth.id needs a signed-in subject")
		}
		return url.QueryEscape(subject), nil
	case "@today":
		return now.UTC().Format(time.DateOnly), nil
	case "@this_week":
		day := utcDay(now)
		start := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
		return start.Format(time.DateOnly) + ".." + start.AddDate(0, 0, 6).Format(time.DateOnly), nil
	case "@this_month":
		start := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
		return start.Format(time.DateOnly) + ".." + start.AddDate(0, 1, -1).Format(time.DateOnly), nil
	default:
		return "", fmt.Errorf("view filter macro %q is not supported", token)
	}
}

func utcDay(now time.Time) time.Time {
	utc := now.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}

// adminViews converts the declared views to the admin metadata shape.
func (d Definition) adminViews() *adminstudio.Views {
	if d.Views == nil {
		return nil
	}
	views := &adminstudio.Views{}
	for _, tab := range d.Views.Tabs {
		views.Tabs = append(views.Tabs, adminstudio.ViewTab{ID: tab.ID, Label: tab.Label, Labels: tab.Labels, Filter: tab.Filter, Icon: tab.Icon})
	}
	if kanban := d.Views.Kanban; kanban != nil {
		views.Kanban = &adminstudio.KanbanView{
			ID: kanban.ID, Label: kanban.Label, Labels: kanban.Labels, Field: kanban.Field, TitleField: kanban.TitleField,
			CardFields: append([]string(nil), kanban.CardFields...), Columns: append([]string(nil), kanban.Columns...),
		}
	}
	if cal := d.Views.Calendar; cal != nil {
		views.Calendar = &adminstudio.CalendarView{
			ID: cal.ID, Label: cal.Label, Labels: cal.Labels, StartsAt: cal.StartsAt, EndsAt: cal.EndsAt,
			ResourceField: cal.ResourceField, TitleField: cal.TitleField,
			ReleasedStates: append([]string(nil), cal.ReleasedStates...),
		}
	}
	return views
}

// ResolveCollectionViews fills each tab's resolved_filter for a signed-in
// subject. Without a subject nothing is resolved (the field stays hidden).
// A tab whose filter cannot be resolved keeps its raw filter and gets no
// resolved_filter, so a bad macro never reaches the client as a resolved
// query. The slice is changed in place.
func ResolveCollectionViews(collections []adminstudio.Collection, subject string, now time.Time) []adminstudio.Collection {
	if strings.TrimSpace(subject) == "" {
		return collections
	}
	for index := range collections {
		views := collections[index].Views
		if views == nil || len(views.Tabs) == 0 {
			continue
		}
		tabs := make([]adminstudio.ViewTab, len(views.Tabs))
		copy(tabs, views.Tabs)
		for tab := range tabs {
			filter, err := ResolveViewFilter(tabs[tab].Filter, subject, now)
			if err != nil {
				continue
			}
			tabs[tab].ResolvedFilter = filter
		}
		clone := *views
		clone.Tabs = tabs
		collections[index].Views = &clone
	}
	return collections
}
