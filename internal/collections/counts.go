package collections

import (
	"context"
	"fmt"
)

// MatchCountGroup is one set of conditions whose matching records are counted.
// The groups of one call are evaluated in a single conditional aggregation, so
// a collection with many saved filter tabs still costs one query.
type MatchCountGroup struct {
	Where []Condition
	AnyOf []Condition
}

// CountMatches returns one count per group, in the order the groups were
// passed. Every group is counted over the records matching base (its filters,
// access rule and tenant scope), so the counts follow the same row access as a
// list. Conditions are validated against the schema first, exactly as
// QueryRecords does, so storage only ever sees known fields.
func (s Service) CountMatches(ctx context.Context, collectionID string, base Query, groups []MatchCountGroup) ([]int, error) {
	if s.Repository == nil {
		return nil, ErrCollectionNotFound
	}
	if len(groups) == 0 {
		return nil, nil
	}
	schema, err := s.GetSchema(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	checkedBase, err := schema.ValidateQuery(Query{
		Limit:       1,
		Where:       base.Where,
		AnyOf:       base.AnyOf,
		AccessRule:  base.AccessRule,
		AuthContext: base.AuthContext,
	})
	if err != nil {
		return nil, err
	}
	checked := make([]MatchCountGroup, 0, len(groups))
	for _, group := range groups {
		query, err := schema.ValidateQuery(Query{Limit: 1, Where: group.Where, AnyOf: group.AnyOf})
		if err != nil {
			return nil, fmt.Errorf("%w: count group: %v", ErrInvalidQuery, err)
		}
		checked = append(checked, MatchCountGroup{Where: query.Where, AnyOf: query.AnyOf})
	}
	return s.Repository.CountMatches(ctx, collectionID, checkedBase, checked)
}
