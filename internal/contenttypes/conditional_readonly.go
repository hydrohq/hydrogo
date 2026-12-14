package contenttypes

import (
	"fmt"
	"net/http"
	"reflect"

	"github.com/hydrohq/hydrogo/internal/collections"
)

// guardConditionalReadOnly enforces `read_only_when` on writes: the Admin UI
// hides or locks the input, but an API caller could still send the field. The
// condition is evaluated on the record as it would be saved, and a change to a
// field that is read-only under it is rejected with 422.
//
// A save replaces the whole record, so a locked field that the caller omits
// would otherwise be erased. The returned map carries the stored values that
// the caller must write back for locked, absent fields.
func (a AdminAPI) guardConditionalReadOnly(r *http.Request, definition Definition, id string, payload map[string]any) (map[string]any, error) {
	var guarded []Field
	for _, field := range definition.Fields {
		if field.ReadOnlyWhen != "" {
			guarded = append(guarded, field)
		}
	}
	if len(guarded) == 0 {
		return nil, nil
	}

	var stored map[string]any
	if id != "" {
		record, err := a.Service.GetRecord(r.Context(), definition.ID, id)
		if err != nil {
			return nil, err
		}
		stored = record.Data
	}

	values := make(map[string]collections.Value, len(stored)+len(payload)+1)
	for key, value := range stored {
		values[key] = toExprValue(value)
	}
	for key, value := range payload {
		values[key] = toExprValue(value)
	}
	// Newly created state-machine records start in States.Initial when the caller
	// omits the state field, so read_only_when must see the resolved initial state.
	if id == "" && definition.States != nil && definition.States.Field != "" && definition.States.Initial != "" {
		if _, hasState := payload[definition.States.Field]; !hasState {
			values[definition.States.Field] = toExprValue(definition.States.Initial)
		}
	}

	var preserve map[string]any
	for _, field := range guarded {
		expr, err := collections.ParseExpr(field.ReadOnlyWhen)
		if err != nil {
			// Definition validation already rejects an unparseable condition.
			continue
		}
		locked, err := expr.EvalBool(func(name string) collections.Value { return values[name] })
		if err != nil || !locked {
			continue
		}
		next, present := payload[field.ID]
		if !present {
			if id != "" {
				if storedVal, hadStored := stored[field.ID]; hadStored {
					if preserve == nil {
						preserve = make(map[string]any)
					}
					preserve[field.ID] = storedVal
				}
			}
			continue
		}
		if id != "" && sameConditionalValue(stored[field.ID], next) {
			continue
		}
		return nil, &hookError{
			http.StatusUnprocessableEntity,
			fmt.Sprintf("%s is read-only while %s", field.ID, field.ReadOnlyWhen),
		}
	}
	return preserve, nil
}

// sameConditionalValue compares a stored value with an incoming one, tolerating
// the JSON number encoding (float64) against storage numbers.
func sameConditionalValue(stored, next any) bool {
	normalizedStored, normalizedNext := toExprValue(stored), toExprValue(next)
	if normalizedStored != nil && normalizedNext != nil {
		return fmt.Sprint(normalizedStored) == fmt.Sprint(normalizedNext)
	}
	return reflect.DeepEqual(stored, next)
}
