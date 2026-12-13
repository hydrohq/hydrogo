package contenttypes

import (
	"fmt"
	"slices"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// Schemas and AdminCollections convert a set of definitions.
func Schemas(definitions []Definition) ([]collections.Schema, error) {
	result := make([]collections.Schema, 0, len(definitions))
	for _, definition := range definitions {
		schema, err := definition.Schema()
		if err != nil {
			return nil, err
		}
		result = append(result, schema)
	}
	return result, linkRollups(result)
}

// linkRollups checks every rollup against the types it totals and tells those
// types which parents depend on them.
func linkRollups(schemas []collections.Schema) error {
	byID := make(map[string]int, len(schemas))
	for index, schema := range schemas {
		byID[schema.ID] = index
	}
	for _, parent := range schemas {
		for _, field := range parent.Fields {
			if field.Rollup == nil {
				continue
			}
			index, ok := byID[field.Rollup.From]
			if !ok {
				return fmt.Errorf("%w: %s.%s totals unknown type %q", ErrInvalidDefinition, parent.ID, field.ID, field.Rollup.From)
			}
			child := schemas[index]
			via, found := schemaField(child, field.Rollup.Via)
			if !found || via.Kind != collections.Relation || via.Relation != parent.ID {
				return fmt.Errorf("%w: %s.%s needs %s.%s to be a relation to %s", ErrInvalidDefinition, parent.ID, field.ID, child.ID, field.Rollup.Via, parent.ID)
			}
			if field.Rollup.Sum != "" {
				if sum, found := schemaField(child, field.Rollup.Sum); !found || sum.Kind != collections.Number {
					return fmt.Errorf("%w: %s.%s sums %s.%s, which is not a number field", ErrInvalidDefinition, parent.ID, field.ID, child.ID, field.Rollup.Sum)
				}
			}
			if !slices.Contains(schemas[index].RollupParents, parent.ID) {
				schemas[index].RollupParents = append(schemas[index].RollupParents, parent.ID)
			}
		}
	}
	return nil
}

func schemaField(schema collections.Schema, id string) (collections.Field, bool) {
	for _, field := range schema.Fields {
		if field.ID == id {
			return field, true
		}
	}
	return collections.Field{}, false
}

// AdminCollections converts the definitions for the admin. With localize
// false (the site has one locale) localized fields are plain fields.
func AdminCollections(definitions []Definition, localize bool) []adminstudio.Collection {
	result := make([]adminstudio.Collection, 0, len(definitions))
	for _, definition := range definitions {
		collection := definition.AdminCollection()
		if !localize {
			collection.Localization = false
			for index := range collection.Fields {
				collection.Fields[index].Localized = false
			}
		}
		result = append(result, collection)
	}
	return result
}
