package contenttypes

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/hydrohq/hydrogo/internal/collections"
)

// parsePublicQuery reads the public API's list parameters:
//
//	filter[field]=v  exact match on a field marked filterable
//	filter[field][op]=v  op is eq, ne, gt, gte, lt, lte, in (comma separated), null (true/false), or contains (substring)
//	search=q         substring match on any field marked searchable
//	sort=field | sort=-field (also created_at, updated_at)
//	after=cursor     continue after metadata.next_cursor (default or created_at/updated_at sort; no offset)
//	limit=n&offset=n
//
// Other parameters are ignored.
func parsePublicQuery(values url.Values, definition Definition) (collections.Query, error) {
	limit, offset, err := pagingValues(values)
	if err != nil {
		return collections.Query{}, err
	}
	query := collections.Query{Limit: limit, Offset: offset}
	filterable, searchable := map[string]bool{}, []string{}
	for _, field := range definition.Fields {
		filterable[field.ID] = field.Filterable
		if field.Searchable {
			searchable = append(searchable, field.ID)
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		entries := values[key]
		switch {
		case key == "sort" || key == "search" || key == "after" || strings.HasPrefix(key, "filter[") ||
			(identifier.MatchString(key) && filterable[key] && !reservedListViewKey(key)):
			if len(entries) != 1 {
				return collections.Query{}, fmt.Errorf("%w: repeated parameter %q", collections.ErrInvalidQuery, key)
			}
		default:
			continue
		}
		value := entries[0]
		switch {
		case key == "sort":
			query.Sort = collections.ParseSort(value)
			if query.Sort != nil {
				for _, field := range definition.Fields {
					if field.Private && field.ID == query.Sort.Field {
						return collections.Query{}, fmt.Errorf("%w: %q cannot be sorted", collections.ErrInvalidQuery, field.ID)
					}
				}
			}
		case key == "after":
			cursor, err := collections.DecodeCursor(value)
			if err != nil {
				return collections.Query{}, err
			}
			query.After = &cursor
		case key == "search":
			if strings.TrimSpace(value) == "" {
				continue
			}
			if len(searchable) == 0 {
				return collections.Query{}, fmt.Errorf("%w: search is not enabled", collections.ErrInvalidQuery)
			}
			for _, field := range searchable {
				query.AnyOf = append(query.AnyOf, collections.Condition{Field: field, Op: collections.Contains, Value: strings.TrimSpace(value)})
			}
		case strings.HasSuffix(key, "]"):
			field, op, err := parseFilterKey(key)
			if err != nil {
				return collections.Query{}, err
			}
			if !filterable[field] {
				return collections.Query{}, fmt.Errorf("%w: %q is not filterable", collections.ErrInvalidQuery, field)
			}
			query.Where = append(query.Where, collections.Condition{Field: field, Op: op, Value: value})
		case identifier.MatchString(key) && filterable[key] && !reservedListViewKey(key):
			// View tabs use the field=value shorthand (owner=@auth.id,
			// status=open, created_at=@today, in(...), from..to). It is the
			// same read filter as filter[field], limited to filterable fields.
			if len(entries) != 1 {
				return collections.Query{}, fmt.Errorf("%w: repeated parameter %q", collections.ErrInvalidQuery, key)
			}
			if strings.TrimSpace(value) == "" {
				continue
			}
			conditions, condErr := viewFilterValue(key, value)
			if condErr != nil {
				return collections.Query{}, fmt.Errorf("%w: %v", collections.ErrInvalidQuery, condErr)
			}
			query.Where = append(query.Where, conditions...)
		default:
			return collections.Query{}, fmt.Errorf("%w: unsupported parameter %q", collections.ErrInvalidQuery, key)
		}
	}
	// One condition is kept free for the published-only filter of drafts types.
	if len(query.Where)+len(query.AnyOf) > collections.MaxQueryConditions-1 {
		return collections.Query{}, fmt.Errorf("%w: too many conditions", collections.ErrInvalidQuery)
	}
	return query, nil
}

// reservedListViewKey reports keys that belong to the list envelope or to
// another list handler (locale, expand), never to a field shorthand filter.
func reservedListViewKey(key string) bool {
	switch key {
	case "locale", "expand", "sort", "search", "after", "limit", "offset", "filter":
		return true
	}
	return false
}

// filterOperators maps the operator suffix of filter[field][op] to its
// collections operator.
var filterOperators = map[string]collections.Operator{
	"eq": collections.Equals, "ne": collections.NotEquals,
	"gt": collections.GreaterThan, "gte": collections.GreaterOrEqual,
	"lt": collections.LessThan, "lte": collections.LessOrEqual,
	"in": collections.In, "null": collections.IsNull,
	"contains": collections.Contains,
}

// parseFilterKey splits "filter[field]" or "filter[field][op]".
func parseFilterKey(key string) (string, collections.Operator, error) {
	inner := key[len("filter[") : len(key)-1]
	field, name := inner, "eq"
	if i := strings.Index(inner, "]["); i >= 0 {
		field, name = inner[:i], inner[i+2:]
	}
	op, ok := filterOperators[name]
	if !ok || strings.ContainsAny(field, "[]") {
		return "", "", fmt.Errorf("%w: unsupported filter %q", collections.ErrInvalidQuery, key)
	}
	return field, op, nil
}

func pagingValues(values url.Values) (int, int, error) {
	limit, offset := 25, 0
	if raw := values.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			return 0, 0, fmt.Errorf("%w: invalid limit", collections.ErrInvalidQuery)
		}
		limit = value
	}
	if raw := values.Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 || value > collections.MaxListOffset {
			return 0, 0, fmt.Errorf("%w: invalid offset", collections.ErrInvalidQuery)
		}
		offset = value
	}
	return limit, offset, nil
}
