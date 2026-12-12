package collections

import (
	"fmt"
	"net/url"
	"strings"
)

type AggregateFunc string

const (
	AggCount AggregateFunc = "count"
	AggSum   AggregateFunc = "sum"
	AggAvg   AggregateFunc = "avg"
	AggMin   AggregateFunc = "min"
	AggMax   AggregateFunc = "max"
)

// DateTruncUnit is a whitelisted time bucket unit for date/datetime grouping.
type DateTruncUnit string

const (
	TruncHour    DateTruncUnit = "hour"
	TruncDay     DateTruncUnit = "day"
	TruncWeek    DateTruncUnit = "week"
	TruncMonth   DateTruncUnit = "month"
	TruncQuarter DateTruncUnit = "quarter"
	TruncYear    DateTruncUnit = "year"
)

const (
	MaxAggregateSpecs = 10
	MaxGroupByFields  = 2
)

var validDateTruncUnits = map[DateTruncUnit]bool{
	TruncHour:    true,
	TruncDay:     true,
	TruncWeek:    true,
	TruncMonth:   true,
	TruncQuarter: true,
	TruncYear:    true,
}

// IsValidDateTrunc reports whether unit is one of the supported date_trunc units.
func IsValidDateTrunc(unit DateTruncUnit) bool {
	return validDateTruncUnits[unit]
}

type AggregateSpec struct {
	Func  AggregateFunc `json:"func"`
	Field string        `json:"field,omitempty"`
	Alias string        `json:"alias"`
}

// GroupBySpec describes one group_by target, optionally bucketed with date_trunc.
type GroupBySpec struct {
	Field     string        `json:"field"`
	DateTrunc DateTruncUnit `json:"date_trunc,omitempty"`
	Alias     string        `json:"alias,omitempty"`
}

type AggregateQuery struct {
	Where        []Condition
	AnyOf        []Condition
	AccessRule   string
	AuthContext  AuthContext
	Aggregates   []AggregateSpec
	GroupBy      []string
	GroupBySpecs []GroupBySpec
}

// EffectiveGroupBy returns GroupBySpecs when populated, or converts legacy
// GroupBy strings into GroupBySpec entries.
func (q AggregateQuery) EffectiveGroupBy() []GroupBySpec {
	if len(q.GroupBySpecs) > 0 {
		return q.GroupBySpecs
	}
	if len(q.GroupBy) == 0 {
		return nil
	}
	out := make([]GroupBySpec, len(q.GroupBy))
	for i, g := range q.GroupBy {
		out[i] = GroupBySpec{Field: g, Alias: g}
	}
	return out
}

// ParseAggregateQuery parses ?aggregate=... (or ?metrics=...), ?group_by=...,
// and optional ?date_trunc=... from URL query parameters.
func ParseAggregateQuery(values url.Values) (AggregateQuery, bool, error) {
	rawAgg := strings.TrimSpace(values.Get("aggregate"))
	if rawAgg == "" {
		rawAgg = strings.TrimSpace(values.Get("metrics"))
	}
	if rawAgg == "" {
		return AggregateQuery{}, false, nil
	}

	var specs []AggregateSpec
	for _, tok := range strings.Split(rawAgg, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		spec, err := parseAggregateToken(tok)
		if err != nil {
			return AggregateQuery{}, false, err
		}
		specs = append(specs, spec)
		if len(specs) > MaxAggregateSpecs {
			return AggregateQuery{}, false, fmt.Errorf("%w: too many aggregate specifications (max %d)", ErrInvalidQuery, MaxAggregateSpecs)
		}
	}
	if len(specs) == 0 {
		return AggregateQuery{}, false, nil
	}

	rawTrunc := DateTruncUnit(strings.ToLower(strings.TrimSpace(values.Get("date_trunc"))))
	if rawTrunc != "" && !IsValidDateTrunc(rawTrunc) {
		return AggregateQuery{}, false, fmt.Errorf("%w: unsupported date_trunc unit %q", ErrInvalidQuery, rawTrunc)
	}

	groupSpecs, groupNames, err := parseGroupByParam(values.Get("group_by"), rawTrunc)
	if err != nil {
		return AggregateQuery{}, false, err
	}

	return AggregateQuery{
		Aggregates:   specs,
		GroupBy:      groupNames,
		GroupBySpecs: groupSpecs,
	}, true, nil
}

func parseAggregateToken(tok string) (AggregateSpec, error) {
	lower := strings.ToLower(tok)
	if lower == "count" || lower == "count(*)" || lower == "count(1)" {
		return AggregateSpec{
			Func:  AggCount,
			Alias: "count",
		}, nil
	}
	var fnName, fieldName string
	if open := strings.IndexByte(tok, '('); open > 0 && strings.HasSuffix(tok, ")") {
		fnName = strings.ToLower(tok[:open])
		fieldName = strings.TrimSpace(tok[open+1 : len(tok)-1])
	} else if colon := strings.IndexByte(tok, ':'); colon > 0 && colon < len(tok)-1 {
		fnName = strings.ToLower(tok[:colon])
		fieldName = strings.TrimSpace(tok[colon+1:])
	} else {
		return AggregateSpec{}, fmt.Errorf("%w: invalid aggregate specification %q", ErrInvalidQuery, tok)
	}
	if !identifier.MatchString(fieldName) {
		return AggregateSpec{}, fmt.Errorf("%w: invalid aggregate field %q", ErrInvalidQuery, fieldName)
	}
	var fn AggregateFunc
	switch fnName {
	case "sum":
		fn = AggSum
	case "avg":
		fn = AggAvg
	case "min":
		fn = AggMin
	case "max":
		fn = AggMax
	default:
		return AggregateSpec{}, fmt.Errorf("%w: unsupported aggregate function %q", ErrInvalidQuery, fnName)
	}
	return AggregateSpec{
		Func:  fn,
		Field: fieldName,
		Alias: fnName + "_" + fieldName,
	}, nil
}

func parseGroupByParam(raw string, defaultTrunc DateTruncUnit) ([]GroupBySpec, []string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		if defaultTrunc != "" {
			return nil, nil, fmt.Errorf("%w: date_trunc requires group_by", ErrInvalidQuery)
		}
		return nil, nil, nil
	}
	var specs []GroupBySpec
	var names []string
	// Split while respecting date_trunc(unit,field) commas.
	tokens := splitGroupByTokens(raw)
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		spec, err := parseGroupByToken(tok, defaultTrunc)
		if err != nil {
			return nil, nil, err
		}
		specs = append(specs, spec)
		names = append(names, spec.Alias)
		if len(specs) > MaxGroupByFields {
			return nil, nil, fmt.Errorf("%w: at most %d group_by fields are allowed", ErrInvalidQuery, MaxGroupByFields)
		}
	}
	return specs, names, nil
}

func splitGroupByTokens(raw string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, raw[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, raw[start:])
	return out
}

func parseGroupByToken(tok string, defaultTrunc DateTruncUnit) (GroupBySpec, error) {
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "date_trunc(") && strings.HasSuffix(tok, ")") {
		inner := tok[len("date_trunc(") : len(tok)-1]
		parts := strings.Split(inner, ",")
		if len(parts) != 2 {
			return GroupBySpec{}, fmt.Errorf("%w: invalid date_trunc %q", ErrInvalidQuery, tok)
		}
		unit := DateTruncUnit(strings.ToLower(strings.TrimSpace(parts[0])))
		field := strings.TrimSpace(parts[1])
		if !IsValidDateTrunc(unit) {
			return GroupBySpec{}, fmt.Errorf("%w: unsupported date_trunc unit %q", ErrInvalidQuery, unit)
		}
		if !identifier.MatchString(field) {
			return GroupBySpec{}, fmt.Errorf("%w: invalid group_by field %q", ErrInvalidQuery, field)
		}
		return GroupBySpec{Field: field, DateTrunc: unit, Alias: field}, nil
	}
	if colon := strings.IndexByte(tok, ':'); colon > 0 && colon < len(tok)-1 {
		field := strings.TrimSpace(tok[:colon])
		unit := DateTruncUnit(strings.ToLower(strings.TrimSpace(tok[colon+1:])))
		if !identifier.MatchString(field) {
			return GroupBySpec{}, fmt.Errorf("%w: invalid group_by field %q", ErrInvalidQuery, field)
		}
		if !IsValidDateTrunc(unit) {
			return GroupBySpec{}, fmt.Errorf("%w: unsupported date_trunc unit %q", ErrInvalidQuery, unit)
		}
		return GroupBySpec{Field: field, DateTrunc: unit, Alias: field}, nil
	}
	if !identifier.MatchString(tok) {
		return GroupBySpec{}, fmt.Errorf("%w: invalid group_by field %q", ErrInvalidQuery, tok)
	}
	return GroupBySpec{Field: tok, DateTrunc: defaultTrunc, Alias: tok}, nil
}

// ValidateAggregateQuery checks every aggregate metric, group_by field,
// date_trunc unit, and filter condition against the schema (fail-closed).
func (s Schema) ValidateAggregateQuery(q AggregateQuery) (AggregateQuery, error) {
	if len(q.Aggregates) == 0 || len(q.Aggregates) > MaxAggregateSpecs {
		return AggregateQuery{}, fmt.Errorf("%w: invalid aggregate count", ErrInvalidQuery)
	}
	if len(q.Where)+len(q.AnyOf) > MaxQueryConditions {
		return AggregateQuery{}, fmt.Errorf("%w: too many conditions", ErrInvalidQuery)
	}

	fields := make(map[string]Field, len(s.Fields))
	for _, field := range s.Fields {
		fields[field.ID] = field
	}

	checkedAggs := make([]AggregateSpec, 0, len(q.Aggregates))
	for _, agg := range q.Aggregates {
		if agg.Alias == "" || !identifier.MatchString(agg.Alias) {
			return AggregateQuery{}, fmt.Errorf("%w: invalid aggregate alias %q", ErrInvalidQuery, agg.Alias)
		}
		switch agg.Func {
		case AggCount:
			if agg.Field != "" {
				return AggregateQuery{}, fmt.Errorf("%w: count does not accept a field", ErrInvalidQuery)
			}
		case AggSum, AggAvg, AggMin, AggMax:
			field, ok := fields[agg.Field]
			if !ok || !identifier.MatchString(agg.Field) || field.Kind != Number {
				return AggregateQuery{}, fmt.Errorf("%w: %s requires a number field of this schema (%q)", ErrInvalidQuery, agg.Func, agg.Field)
			}
		default:
			return AggregateQuery{}, fmt.Errorf("%w: unsupported aggregate function %q", ErrInvalidQuery, agg.Func)
		}
		checkedAggs = append(checkedAggs, agg)
	}

	rawGroups := q.EffectiveGroupBy()
	if len(rawGroups) > MaxGroupByFields {
		return AggregateQuery{}, fmt.Errorf("%w: at most %d group_by fields are allowed", ErrInvalidQuery, MaxGroupByFields)
	}
	checkedGroups := make([]GroupBySpec, 0, len(rawGroups))
	groupNames := make([]string, 0, len(rawGroups))
	seenGroups := make(map[string]bool, len(rawGroups))
	for _, grp := range rawGroups {
		if !identifier.MatchString(grp.Field) {
			return AggregateQuery{}, fmt.Errorf("%w: invalid group_by field %q", ErrInvalidQuery, grp.Field)
		}
		alias := grp.Alias
		if alias == "" {
			alias = grp.Field
		}
		if !identifier.MatchString(alias) {
			return AggregateQuery{}, fmt.Errorf("%w: invalid group_by alias %q", ErrInvalidQuery, alias)
		}
		if seenGroups[alias] {
			return AggregateQuery{}, fmt.Errorf("%w: duplicate group_by %q", ErrInvalidQuery, alias)
		}
		seenGroups[alias] = true

		if grp.DateTrunc != "" && !IsValidDateTrunc(grp.DateTrunc) {
			return AggregateQuery{}, fmt.Errorf("%w: unsupported date_trunc unit %q", ErrInvalidQuery, grp.DateTrunc)
		}

		isSystemTime := grp.Field == SortCreatedAt || grp.Field == SortUpdatedAt
		if isSystemTime {
			// System timestamps are always valid for date_trunc or direct grouping.
		} else {
			field, ok := fields[grp.Field]
			if !ok {
				return AggregateQuery{}, fmt.Errorf("%w: unknown group_by field %q", ErrInvalidQuery, grp.Field)
			}
			if grp.DateTrunc != "" {
				if field.Kind != DateTime {
					return AggregateQuery{}, fmt.Errorf("%w: date_trunc requires a datetime field (%q is %s)", ErrInvalidQuery, grp.Field, field.Kind)
				}
			} else if !isGroupableKind(field.Kind) {
				return AggregateQuery{}, fmt.Errorf("%w: field %q (%s) cannot be grouped", ErrInvalidQuery, grp.Field, field.Kind)
			}
		}

		checkedGroups = append(checkedGroups, GroupBySpec{
			Field:     grp.Field,
			DateTrunc: grp.DateTrunc,
			Alias:     alias,
		})
		groupNames = append(groupNames, alias)
	}

	result := AggregateQuery{
		AccessRule:   q.AccessRule,
		AuthContext:  q.AuthContext,
		Aggregates:   checkedAggs,
		GroupBy:      groupNames,
		GroupBySpecs: checkedGroups,
	}
	for _, group := range []struct {
		in  []Condition
		out *[]Condition
	}{{q.Where, &result.Where}, {q.AnyOf, &result.AnyOf}} {
		for _, condition := range group.in {
			checked, err := validateCondition(fields, condition)
			if err != nil {
				return AggregateQuery{}, err
			}
			*group.out = append(*group.out, checked)
		}
	}
	return result, nil
}

func isGroupableKind(kind FieldKind) bool {
	switch kind {
	case Text, Select, Boolean, DateTime, Relation:
		return true
	}
	return false
}
