package contenttypes

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/hydrohq/hydrogo/internal/collections"
)

// Access limits who sees which records of a type. A record belongs to the
// user whose e-mail address its Owner text field holds. Users without the All
// permission read, change and delete only their own records and are recorded
// as the owner of what they create; holders of All (admins always) see
// everything. Public reads are not affected: only the admin API knows users.
type Access struct {
	Owner string `json:"owner" yaml:"owner"`
	All   string `json:"all" yaml:"all"`
}

var errNotOwner = errors.New("record belongs to someone else")

// restriction reports whether the caller is limited to their own records
// and, if so, the owner value that identifies them.
func (a AdminAPI) restriction(r *http.Request, definition Definition) (string, bool) {
	if definition.Access == nil || (a.Can != nil && a.Can(r, definition.Access.All)) {
		return "", false
	}
	if a.Subject == nil {
		return "", true
	}
	return a.Subject(r), true
}

// owns reports whether the stored record belongs to subject. A caller with
// no identity owns nothing.
func (a AdminAPI) owns(ctx context.Context, definition Definition, subject, id string) bool {
	if subject == "" {
		return false
	}
	record, err := a.Service.GetRecord(ctx, definition.ID, id)
	if err != nil {
		return false
	}
	owner, _ := record.Data[definition.Access.Owner].(string)
	return owner == subject
}

// scopePayload applies the restriction to a write: the caller may only touch
// their own records and always ends up as the owner.
func (a AdminAPI) scopePayload(r *http.Request, definition Definition, id string, payload map[string]any) error {
	subject, restricted := a.restriction(r, definition)
	if !restricted {
		return nil
	}
	if subject == "" || (id != "" && !a.owns(r.Context(), definition, subject, id)) {
		if id == "" {
			return errBatchForbidden
		}
		return collections.ErrRecordNotFound
	}
	payload[definition.Access.Owner] = subject
	return nil
}

func (a AdminAPI) visibleTo(r *http.Request) func(Definition, collections.Record) bool {
	return func(definition Definition, record collections.Record) bool {
		// A related type has its own permissions: expanding into it must not
		// show what a direct read would refuse.
		if !a.allowed(r, definition, true, false) {
			return false
		}
		subject, restricted := a.restriction(r, definition)
		if !restricted {
			return true
		}
		owner, _ := record.Data[definition.Access.Owner].(string)
		return subject != "" && owner == subject
	}
}

// fieldReadable reports whether the caller may see a field. Fail-closed when Can is nil.
func (a AdminAPI) fieldReadable(r *http.Request, field Field) bool {
	if field.Permission != "" && (a.Can == nil || !a.Can(r, field.Permission)) {
		return false
	}
	if field.ReadPermission != "" && (a.Can == nil || !a.Can(r, field.ReadPermission)) {
		return false
	}
	return true
}

// fieldWritable reports whether the caller may set or modify a field guarded by
// WritePermission. Fail-closed when Can is nil.
func (a AdminAPI) fieldWritable(r *http.Request, field Field) bool {
	if field.WritePermission == "" {
		return true
	}
	return a.Can != nil && a.Can(r, field.WritePermission)
}

var errFieldWriteForbidden = errors.New("forbidden to modify field")

type fieldWriteForbiddenError struct {
	fieldID string
}

func (e *fieldWriteForbiddenError) Error() string {
	return "forbidden to modify field: " + e.fieldID
}

func (e *fieldWriteForbiddenError) Unwrap() error {
	return errFieldWriteForbidden
}

// checkWritePermissions rejects writes that attempt to set or modify any
// write_permission-protected field the caller lacks permission for, and returns
// the stored values of protected fields the payload leaves out. A save replaces
// the whole record, so those values must be carried over or an unauthorized
// caller would silently delete a field they never touched.
//
// For updates it also returns the version the comparison was made against.
// Callers must write with that expectedVersion so a concurrent change cannot
// slip between the check and the write: the guarded update then fails with
// ErrVersionConflict instead of silently overwriting a newer, authorized value.
func (a AdminAPI) checkWritePermissions(r *http.Request, definition Definition, id string, payload map[string]any) (int, bool, map[string]any, error) {
	var protected []Field
	for _, field := range definition.Fields {
		if !a.fieldWritable(r, field) {
			protected = append(protected, field)
		}
	}
	if len(protected) == 0 {
		return 0, false, nil, nil
	}
	if id == "" {
		for _, field := range protected {
			if _, present := payload[field.ID]; present {
				return 0, true, nil, &fieldWriteForbiddenError{fieldID: field.ID}
			}
		}
		return 0, false, nil, nil
	}
	for _, field := range protected {
		if _, present := payload[field.ID]; !present {
			continue
		}
		if !a.fieldReadable(r, field) {
			return 0, true, nil, &fieldWriteForbiddenError{fieldID: field.ID}
		}
	}
	record, err := a.Service.GetRecord(r.Context(), definition.ID, id)
	if err != nil {
		return 0, true, nil, err
	}
	preserve := make(map[string]any, len(protected))
	for _, field := range protected {
		newVal, present := payload[field.ID]
		storedVal, hadStored := record.Data[field.ID]
		if !present {
			if hadStored {
				preserve[field.ID] = storedVal
			}
			continue
		}
		if !hadStored {
			if newVal != nil {
				return 0, true, nil, &fieldWriteForbiddenError{fieldID: field.ID}
			}
			continue
		}
		if !fieldValuesEqual(newVal, storedVal) {
			return 0, true, nil, &fieldWriteForbiddenError{fieldID: field.ID}
		}
	}
	return record.Version, true, preserve, nil
}

func fieldValuesEqual(a, b any) bool {
	if fa, ok := asFloat64(a); ok {
		if fb, ok := asFloat64(b); ok {
			return fa == fb
		}
	}
	return reflect.DeepEqual(a, b)
}

func asFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	default:
		return 0, false
	}
}

// hiddenFields lists the fields of definition the caller may not see.
func (a AdminAPI) hiddenFields(r *http.Request, definition Definition) []Field {
	var hidden []Field
	for _, field := range definition.Fields {
		if !a.fieldReadable(r, field) {
			hidden = append(hidden, field)
		}
	}
	return hidden
}

// keepHidden makes a write leave fields the caller may not see alone: values
// they send are dropped and, for an existing record, the stored values carry
// over (a save replaces the whole record). It returns the version of the record
// it read so the write can be bound to it; a concurrent change then fails with
// ErrVersionConflict instead of overwriting a value read before the change.
func (a AdminAPI) keepHidden(r *http.Request, definition Definition, id string, payload map[string]any) (int, error) {
	hidden := a.hiddenFields(r, definition)
	if len(hidden) == 0 || id == "" {
		return 0, nil
	}
	record, err := a.Service.GetRecord(r.Context(), definition.ID, id)
	if err != nil {
		return 0, err
	}
	for _, field := range hidden {
		delete(payload, field.ID)
		if value, ok := record.Data[field.ID]; ok {
			payload[field.ID] = value
		}
	}
	return record.Version, nil
}

// checkFilters rejects filters and sorts on fields the caller may not see,
// which would otherwise reveal their values by inference.
func (a AdminAPI) checkFilters(r *http.Request, definition Definition, query collections.Query) error {
	hidden := map[string]bool{}
	for _, field := range a.hiddenFields(r, definition) {
		hidden[field.ID] = true
	}
	conditions := append(append([]collections.Condition{}, query.Where...), query.AnyOf...)
	for _, condition := range conditions {
		if hidden[condition.Field] || a.lineRollupHidden(r, definition, condition.Field) {
			return collections.ErrInvalidQuery
		}
	}
	if query.Sort != nil && (hidden[query.Sort.Field] || a.lineRollupHidden(r, definition, query.Sort.Field)) {
		return collections.ErrInvalidQuery
	}
	return nil
}
