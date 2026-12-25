package contenttypes

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

// CalendarView is a time grid built from two datetime fields of a type. A type
// has at most one calendar: the field is a single view, not a list.
type CalendarView struct {
	ID     string            `json:"id,omitempty" yaml:"id,omitempty"`
	Label  string            `json:"label,omitempty" yaml:"label,omitempty"`
	Labels map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	// StartsAt and EndsAt name datetime fields; a record occupies the half-open
	// interval [starts_at, ends_at).
	StartsAt string `json:"starts_at" yaml:"starts_at"`
	EndsAt   string `json:"ends_at" yaml:"ends_at"`
	// ResourceField optionally names the text, select or relation field that
	// books the slot. Only records with the same resource conflict; without
	// it every record of the type shares one resource.
	ResourceField string `json:"resource_field,omitempty" yaml:"resource_field,omitempty"`
	// TitleField optionally names the text field shown as the event title.
	TitleField string `json:"title_field,omitempty" yaml:"title_field,omitempty"`
	// ReleasedStates names states of the type's state machine that release the
	// slot (a cancelled or rejected reservation), so it can be booked again.
	// A record in any other state keeps the slot until it is deleted.
	ReleasedStates []string `json:"released_states,omitempty" yaml:"released_states,omitempty"`
}

// calendarView returns the type's calendar view or nil.
func (d Definition) calendarView() *CalendarView {
	if d.Views == nil {
		return nil
	}
	return d.Views.Calendar
}

// validateCalendarView checks the declared calendar view against the type's fields.
func (d Definition) validateCalendarView() error {
	view := d.calendarView()
	if view == nil {
		return nil
	}
	if view.ID != "" && !identifier.MatchString(view.ID) {
		return fmt.Errorf("%w: calendar id %q must be lowercase letters, digits and underscores", ErrInvalidDefinition, view.ID)
	}
	fields := make(map[string]Field, len(d.Fields))
	for _, field := range d.Fields {
		fields[field.ID] = field
	}
	if strings.TrimSpace(view.StartsAt) == "" || strings.TrimSpace(view.EndsAt) == "" {
		return fmt.Errorf("%w: calendar needs starts_at and ends_at", ErrInvalidDefinition)
	}
	if view.StartsAt == view.EndsAt {
		return fmt.Errorf("%w: calendar starts_at and ends_at must differ", ErrInvalidDefinition)
	}
	for _, key := range []struct{ name, id string }{{"starts_at", view.StartsAt}, {"ends_at", view.EndsAt}} {
		field, ok := fields[key.id]
		if !ok || field.Kind != "datetime" {
			return fmt.Errorf("%w: calendar %s must name a datetime field (%q)", ErrInvalidDefinition, key.name, key.id)
		}
	}
	if view.TitleField != "" {
		field, ok := fields[view.TitleField]
		if !ok || field.Kind != "text" {
			return fmt.Errorf("%w: calendar title_field must name a text field (%q)", ErrInvalidDefinition, view.TitleField)
		}
	}
	if view.ResourceField != "" {
		field, ok := fields[view.ResourceField]
		if !ok || !oneOf(field.Kind, "text", "select", "relation") || field.Many {
			return fmt.Errorf("%w: calendar resource_field must name a text, select or single relation field (%q)", ErrInvalidDefinition, view.ResourceField)
		}
	}
	if len(view.ReleasedStates) > 0 {
		if d.States == nil || d.States.Field == "" {
			return fmt.Errorf("%w: calendar released_states needs a states machine on the type", ErrInvalidDefinition)
		}
		stateField, ok := fields[d.States.Field]
		if !ok || stateField.Kind != "select" {
			return fmt.Errorf("%w: calendar released_states needs a select state field (%q)", ErrInvalidDefinition, d.States.Field)
		}
		seen := make(map[string]bool, len(view.ReleasedStates))
		for _, state := range view.ReleasedStates {
			if state == "" || seen[state] || !containsString(stateField.Options, state) {
				return fmt.Errorf("%w: calendar released_states names unknown or duplicate state %q", ErrInvalidDefinition, state)
			}
			// The initial state is a live reservation, not a released one:
			// listing it would open the slot to everyone as soon as a record is
			// created, silently disabling the guard.
			if state == d.States.Initial {
				return fmt.Errorf("%w: calendar released_states cannot include the initial state %q", ErrInvalidDefinition, state)
			}
			// A released state is terminal: a state that can still move on
			// would keep the slot while the record is no longer a reservation.
			for _, step := range d.States.Transitions {
				if step.From == state {
					return fmt.Errorf("%w: calendar released_states state %q is not terminal", ErrInvalidDefinition, state)
				}
			}
			seen[state] = true
		}
		if len(view.ReleasedStates) > 8 {
			return fmt.Errorf("%w: calendar released_states takes at most 8 states", ErrInvalidDefinition)
		}
	}
	return nil
}

func containsString(list []string, wanted string) bool {
	for _, item := range list {
		if item == wanted {
			return true
		}
	}
	return false
}

// Calendar endpoint bounds.
const (
	calendarDefaultLimit = 100
	calendarMaxLimit     = 500
)

// calendarWriteError answers calendar-specific write failures and reports
// whether it handled the error. The slot guard lives in the collections layer
// (see collections.CalendarGuard), so both this route and every other writer
// produce the same errors.
func calendarWriteError(w http.ResponseWriter, r *http.Request, err error) bool {
	var conflict *collections.CalendarConflictError
	if errors.As(err, &conflict) {
		api.WriteErrorCode(w, r, http.StatusConflict, "calendar_conflict", "the time slot overlaps another record", map[string]string{
			"record_id": conflict.RecordID,
			"starts_at": conflict.StartsAt,
			"ends_at":   conflict.EndsAt,
			"resource":  conflict.Resource,
		})
		return true
	}
	var window *collections.CalendarWindowError
	if errors.As(err, &window) {
		api.WriteError(w, r, http.StatusBadRequest, "invalid calendar window", map[string]string{window.Field: window.Message})
		return true
	}
	if errors.Is(err, collections.ErrCalendarVersionRequired) {
		// Chosen over 400 to match the optimistic-concurrency story: a calendar
		// type always requires the version of the record being changed, so a
		// missing one is the same class of failure as a stale one.
		api.WriteError(w, r, http.StatusConflict, "a version is required to change a calendar record", map[string]string{"version": "required"})
		return true
	}
	return false
}

// requestTenant returns the tenant id of the request (see tenant package).
func requestTenant(r *http.Request) string {
	if scope, err := tenant.FromContext(r.Context()); err == nil && scope.TenantID != "" {
		return scope.TenantID
	}
	return "default"
}

// calendarLocks is the shared in-process registry the admin API uses when
// AdminAPI.CalendarLocks is nil.
var calendarLocks = NewKeyedMutex()

func (a AdminAPI) locks() *KeyedMutex {
	if a.CalendarLocks != nil {
		return a.CalendarLocks
	}
	return calendarLocks
}

func (a AdminAPI) idempotency() *IdempotencyStore {
	if a.WriteIdempotency != nil {
		return a.WriteIdempotency
	}
	return defaultIdempotency
}

// publicIdempotency is the store the public API uses for calendar writes when
// PublicAPI.Idempotency is nil. It is separate from the admin store so the two
// namespaces cannot collide on a key.
var publicIdempotency = NewIdempotencyStore(DefaultIdempotencyEntries)

func (p PublicAPI) idempotency() *IdempotencyStore {
	if p.Idempotency != nil {
		return p.Idempotency
	}
	return publicIdempotency
}

// publicLocks orders public calendar writes inside this process.
var publicLocks = NewKeyedMutex()

func (p PublicAPI) locks() *KeyedMutex {
	if p.CalendarLocks != nil {
		return p.CalendarLocks
	}
	return publicLocks
}

var errCalendarKeyRequired = errors.New("idempotency key required")

// calendarWriteKey reads the idempotency key of a write. A calendar write must
// carry one on every route (admin, batch, public): a retried reservation would
// otherwise collide with its own first attempt instead of replaying it.
func calendarWriteKey(r *http.Request, definition Definition, payload map[string]any) (string, error) {
	key, err := idempotencyKey(r, payload)
	if err != nil {
		return "", err
	}
	if key == "" && definition.calendarView() != nil {
		return "", errCalendarKeyRequired
	}
	return key, nil
}

// writeCalendarKeyError answers an unusable or missing key of a calendar write.
func writeCalendarKeyError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errCalendarKeyRequired) {
		api.WriteErrorCode(w, r, http.StatusBadRequest, "idempotency_key_required", "a calendar write requires an Idempotency-Key header or a payload idempotency_key", nil)
		return
	}
	api.WriteError(w, r, http.StatusBadRequest, "invalid idempotency key", nil)
}

func calendarLockKey(tenantID, typeID, resource string) string {
	return "calendar:" + tenantID + ":" + typeID + ":" + resource
}

// calendarTime parses a query parameter or payload time: RFC 3339 or the short
// forms a datetime field also accepts.
func calendarTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range storageDateLayouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

// calendar answers GET /api/v1/admin/content/{type}/calendar: the records
// overlapping [?from, ?to), optionally narrowed to one ?resource. Records are
// filtered like a list (read authorization, owner access, hidden fields) and
// paged with ?limit (default 100, at most 500) and ?offset.
func (a AdminAPI) calendar(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	view := definition.calendarView()
	if view == nil {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	values := r.URL.Query()
	from, fromOK := calendarTime(values.Get("from"))
	to, toOK := calendarTime(values.Get("to"))
	if !fromOK || !toOK {
		api.WriteError(w, r, http.StatusBadRequest, "from and to are required", nil)
		return
	}
	if !from.Before(to) {
		api.WriteError(w, r, http.StatusBadRequest, "from must be before to", nil)
		return
	}
	limit := calendarDefaultLimit
	if raw := values.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > calendarMaxLimit {
			api.WriteError(w, r, http.StatusBadRequest, "invalid list query", nil)
			return
		}
		limit = value
	}
	offset := 0
	if raw := values.Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 || value > collections.MaxListOffset {
			api.WriteError(w, r, http.StatusBadRequest, "invalid list query", nil)
			return
		}
		offset = value
	}
	query := collections.Query{Limit: limit, Offset: offset, Where: []collections.Condition{
		{Field: view.StartsAt, Op: collections.LessThan, Value: to.Format(time.RFC3339)},
		{Field: view.EndsAt, Op: collections.GreaterThan, Value: from.Format(time.RFC3339)},
	}, Sort: &collections.Sort{Field: view.StartsAt}}
	if resource := values.Get("resource"); resource != "" {
		if view.ResourceField == "" {
			api.WriteError(w, r, http.StatusBadRequest, "this calendar has no resource", nil)
			return
		}
		query.Where = append(query.Where, collections.Condition{Field: view.ResourceField, Op: collections.Equals, Value: resource})
	}
	// Saved view tabs and field filters stay applied in the Schedule view:
	// everything except the calendar window envelope is read with the same
	// rules as the list endpoint.
	filterValues := url.Values{}
	for key, entries := range values {
		switch key {
		case "from", "to", "resource", "limit", "offset":
			continue
		}
		filterValues[key] = entries
	}
	if len(filterValues) > 0 {
		parsed, parseErr := parsePublicQuery(filterValues, definition)
		if parseErr != nil {
			writeServiceError(w, r, parseErr, collections.Schema{})
			return
		}
		if err := applyStatusFilter(&parsed, definition, filterValues); err != nil {
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
		query.Where = append(query.Where, parsed.Where...)
		query.AnyOf = append(query.AnyOf, parsed.AnyOf...)
	}
	if err := a.checkFilters(r, definition, query); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	if subject, restricted := a.restriction(r, definition); restricted {
		if subject == "" {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return
		}
		query.Where = append(query.Where, collections.Condition{Field: definition.Access.Owner, Op: collections.Equals, Value: subject})
	}
	records, hasMore, err := a.page(r, definition.ID, query)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	items := make([]map[string]any, 0, len(records))
	for _, record := range records {
		items = append(items, a.present(r, definition.ID, Flatten(record)))
	}
	api.WriteList(w, items, api.PaginationMeta{Limit: limit, Offset: offset, HasMore: hasMore})
}
