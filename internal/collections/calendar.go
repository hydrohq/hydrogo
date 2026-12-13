package collections

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/hydrohq/hydrogo/internal/tenant"
)

// A calendar view books records into half-open time slots [starts_at, ends_at)
// per resource. The guard lives here, in the one save path every writer uses
// (admin API, admin batch, public API, public batch, revisions), so a write can
// never skip it by taking another route.
//
// Two layers keep two records out of one slot:
//
//   - an in-process keyed mutex, which orders writers handled by this process;
//   - a transaction scoped database advisory lock (Postgres), which orders
//     writers across processes, plus the overlapping-record re-check inside the
//     same transaction.
//
// The re-check runs after both locks, so a conflict cannot be committed even
// when the store's isolation level would not see the other writer on its own.

var (
	// ErrCalendarConflict refuses a write whose slot overlaps another record.
	ErrCalendarConflict = errors.New("calendar_conflict")
	// ErrCalendarVersionRequired refuses a calendar update without a version:
	// two editors of one slot would otherwise silently overwrite each other.
	ErrCalendarVersionRequired = errors.New("calendar_version_required")
	// ErrCalendarWindow refuses a write whose slot bounds are missing or do not
	// form a forward interval.
	ErrCalendarWindow = errors.New("invalid calendar window")
)

// CalendarGuard names the fields of a calendar view on the schema: the slot
// bounds and the optional resource that books it.
type CalendarGuard struct {
	StartsAt      string `json:"starts_at"`
	EndsAt        string `json:"ends_at"`
	ResourceField string `json:"resource_field,omitempty"`
	// ReleasedStates names the states of the type's state machine that give a
	// slot back (a cancelled or rejected reservation). A record in one of them
	// does not block the slot, so it can be booked again.
	ReleasedStates []string `json:"released_states,omitempty"`
}

// CalendarConflictError carries the record that already holds part of the slot.
type CalendarConflictError struct {
	RecordID string
	StartsAt string
	EndsAt   string
	Resource string
}

func (e *CalendarConflictError) Error() string {
	return "the time slot overlaps record " + e.RecordID
}

func (e *CalendarConflictError) Unwrap() error { return ErrCalendarConflict }

// CalendarWindowError names the field of a missing or invalid slot bound.
type CalendarWindowError struct {
	Field   string
	Message string
}

func (e *CalendarWindowError) Error() string { return "invalid calendar window: " + e.Field }
func (e *CalendarWindowError) Unwrap() error { return ErrCalendarWindow }

// AdvisoryLocker is implemented by repositories that can take a slot lock that
// spans a transaction. Postgres takes a transaction scoped database advisory
// lock (released by the commit, so the returned release is a no-op); other
// stores fall back to the in-process mutex and the transactional re-check.
type AdvisoryLocker interface {
	AdvisoryLock(ctx context.Context, key string) (release func(), err error)
}

// calendarLocks orders calendar writers inside this process when the Service
// does not carry its own registry.
var calendarLocks = NewKeyedMutex()

// calendarScan bounds the overlapping records read inside the write
// transaction. One conflict is enough to refuse the write.
const calendarScan = 50

type KeyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyedLock
}

type keyedLock struct {
	mu   sync.Mutex
	refs int
}

// NewKeyedMutex returns an empty per-key lock registry.
func NewKeyedMutex() *KeyedMutex {
	return &KeyedMutex{locks: make(map[string]*keyedLock)}
}

func (k *KeyedMutex) Lock(key string) func() {
	k.mu.Lock()
	entry, ok := k.locks[key]
	if !ok {
		entry = &keyedLock{}
		k.locks[key] = entry
	}
	entry.refs++
	k.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		k.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}

// calendarLockKey scopes a slot to its tenant, type and resource.
func (g CalendarGuard) lockKey(ctx context.Context, typeID, resource string) string {
	tenantID := "default"
	if scope, err := tenant.FromContext(ctx); err == nil && scope.TenantID != "" {
		tenantID = scope.TenantID
	}
	return "calendar:" + tenantID + ":" + typeID + ":" + resource
}

// calendarLayouts are the datetime spellings the guard accepts, matching the
// query and validation parsers.
var calendarLayouts = []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"}

func calendarParse(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range calendarLayouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

// slot reads the slot bounds and the resource out of a write payload. Both
// bounds are required for a calendar type and must form a forward interval.
func (g CalendarGuard) slot(data map[string]any) (time.Time, time.Time, string, error) {
	read := func(field string) (time.Time, error) {
		text, ok := data[field].(string)
		if !ok || strings.TrimSpace(text) == "" {
			return time.Time{}, &CalendarWindowError{Field: field, Message: "required"}
		}
		parsed, ok := calendarParse(text)
		if !ok {
			return time.Time{}, &CalendarWindowError{Field: field, Message: "invalid"}
		}
		return parsed, nil
	}
	start, err := read(g.StartsAt)
	if err != nil {
		return time.Time{}, time.Time{}, "", err
	}
	end, err := read(g.EndsAt)
	if err != nil {
		return time.Time{}, time.Time{}, "", err
	}
	if !start.Before(end) {
		return time.Time{}, time.Time{}, "", &CalendarWindowError{Field: g.EndsAt, Message: "must be after " + g.StartsAt}
	}
	resource := ""
	if g.ResourceField != "" {
		resource, _ = data[g.ResourceField].(string)
	}
	return start, end, resource, nil
}

// calendarLocks returns the process lock registry of the Service.
func (s Service) calendarLocks() *KeyedMutex {
	if s.CalendarLocksRegistry != nil {
		return s.CalendarLocksRegistry
	}
	return calendarLocks
}

// saveCalendar writes one record behind the calendar guard: it takes the
// process lock and the database advisory lock, re-reads the overlapping
// records, and saves in that same transaction.
func (s Service) saveCalendar(ctx context.Context, schema Schema, id string, data map[string]any, expectedVersion int, save func(Service) (Record, error)) (Record, error) {
	guard := schema.Calendar
	start, end, resource, err := guard.slot(data)
	if err != nil {
		return Record{}, err
	}
	if id != "" && expectedVersion < 1 {
		return Record{}, ErrCalendarVersionRequired
	}
	lockKey := guard.lockKey(ctx, schema.ID, resource)
	unlock := s.calendarLocks().Lock(lockKey)
	defer unlock()

	var saved Record
	err = s.InTransaction(ctx, func(tx Service) error {
		if locker, ok := tx.Repository.(AdvisoryLocker); ok {
			release, err := locker.AdvisoryLock(ctx, lockKey)
			if err != nil {
				return err
			}
			defer release()
		}
		// Only parameterized conditions: field ids come from the validated
		// schema and values are bound by the store.
		query := Query{Limit: calendarScan, Where: []Condition{
			{Field: guard.StartsAt, Op: LessThan, Value: end.Format(time.RFC3339)},
			{Field: guard.EndsAt, Op: GreaterThan, Value: start.Format(time.RFC3339)},
		}}
		if guard.ResourceField != "" {
			query.Where = append(query.Where, Condition{Field: guard.ResourceField, Op: Equals, Value: resource})
		}
		if err := tx.checkCalendarSlot(ctx, schema, id, data); err != nil {
			return err
		}
		saved, err = save(tx)
		return err
	})
	if err != nil {
		return Record{}, err
	}
	return saved, nil
}

// checkCalendarSlot returns a conflict error when data's slot overlaps another
// record of the same type and resource. The record id is excluded, so an
// update or an amend does not conflict with the record it replaces. Records in
// a released state give their slot back and do not block.
func (s Service) checkCalendarSlot(ctx context.Context, schema Schema, id string, data map[string]any) error {
	guard := schema.Calendar
	if guard == nil {
		return nil
	}
	start, end, resource, err := guard.slot(data)
	if err != nil {
		return err
	}
	// Only parameterized conditions: field ids come from the validated schema
	// and values are bound by the store.
	query := Query{Limit: calendarScan, Where: []Condition{
		{Field: guard.StartsAt, Op: LessThan, Value: end.Format(time.RFC3339)},
		{Field: guard.EndsAt, Op: GreaterThan, Value: start.Format(time.RFC3339)},
	}}
	if guard.ResourceField != "" {
		query.Where = append(query.Where, Condition{Field: guard.ResourceField, Op: Equals, Value: resource})
	}
	if len(guard.ReleasedStates) > 0 && schema.States != nil && schema.States.Field != "" {
		// NotEquals also matches records with no state, so an unset state is
		// not treated as released.
		for _, state := range guard.ReleasedStates {
			query.Where = append(query.Where, Condition{Field: schema.States.Field, Op: NotEquals, Value: state})
		}
	}
	overlapping, err := s.QueryRecords(ctx, schema.ID, query)
	if err != nil {
		return err
	}
	for _, other := range overlapping {
		if other.ID == id {
			continue
		}
		return &CalendarConflictError{
			RecordID: other.ID,
			StartsAt: calendarText(other.Data, guard.StartsAt),
			EndsAt:   calendarText(other.Data, guard.EndsAt),
			Resource: calendarText(other.Data, guard.ResourceField),
		}
	}
	return nil
}

func calendarText(data map[string]any, field string) string {
	if field == "" {
		return ""
	}
	text, _ := data[field].(string)
	return text
}
