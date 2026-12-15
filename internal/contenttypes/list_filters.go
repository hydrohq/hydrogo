package contenttypes

import (
	"fmt"
	"net/url"

	"github.com/hydrohq/hydrogo/internal/collections"
)

// applyStatusFilter reads ?status= for a list. For a drafts type it selects
// the publication state (draft or published). For any other type "status" is
// an ordinary field: when it is a filterable field, parsePublicQuery already
// added the equality/range condition from the field=value shorthand. When it
// is not, the parameter stays an invalid list query as before.
func applyStatusFilter(query *collections.Query, definition Definition, values url.Values) error {
	entries, present := values["status"]
	if !present || len(entries) == 0 {
		return nil
	}
	if len(entries) != 1 {
		return fmt.Errorf("%w: repeated status", collections.ErrInvalidQuery)
	}
	status := entries[0]
	if status == "" {
		return nil
	}
	if definition.Drafts {
		if status != StatusDraft && status != StatusPublished {
			return fmt.Errorf("%w: status must be draft or published", collections.ErrInvalidQuery)
		}
		query.Where = append(query.Where, collections.Condition{Field: StatusField, Op: collections.Equals, Value: status})
		return nil
	}
	if field, found := fieldByID(definition, StatusField); found && field.Filterable {
		return nil
	}
	return fmt.Errorf("%w: unsupported status filter", collections.ErrInvalidQuery)
}
