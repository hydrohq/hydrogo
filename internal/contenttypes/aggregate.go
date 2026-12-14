package contenttypes

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// Aggregate paths appended to a type's admin path.
const (
	AdminAggregatePath = "/aggregate"
	AggregatePath      = "/_aggregate"
)

// Limits of one aggregation. Sums/avgs/mins/maxs are exact decimals computed on
// the server from the matching records, so a request may not match more than
// MaxAggregateRecords (narrow it with filters), may not form more than
// MaxAggregateGroups groups, and is bounded by AggregateTimeout.
const (
	MaxAggregateRecords = 20000
	MaxAggregateGroups  = 1000
	maxAggregateSums    = 10
	AggregateTimeout    = 10 * time.Second
)

var errAggregate = errors.New("invalid aggregate")

type aggregateGroup struct {
	Key   any               `json:"key,omitempty"`
	Keys  map[string]any    `json:"keys,omitempty"`
	Count int               `json:"count"`
	Sums  map[string]string `json:"sums,omitempty"`
	Avgs  map[string]string `json:"avgs,omitempty"`
	Mins  map[string]string `json:"mins,omitempty"`
	Maxs  map[string]string `json:"maxs,omitempty"`
}

type adminMetric struct {
	fn    collections.AggregateFunc
	field Field
}

type adminGroupTarget struct {
	spec     collections.GroupBySpec
	isSystem bool
	field    Field
}

// aggregate computes exact decimal aggregations (count, sum, avg, min, max)
// optionally grouped by up to 2 whitelisted fields (with optional date_trunc).
// The same filters as the list apply (filter[...], search, status), and so do
// row access, field permissions, tenant scoping, and a bounded query timeout.
//
//	GET /api/v1/admin/content/deals/aggregate?group_by=stage&metrics=count,sum:amount,avg:amount
//	GET /api/v1/admin/content/deals/_aggregate?group_by=stage&sum=amount,tax&filter[owner]=x
func (a AdminAPI) aggregate(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid query string", nil)
		return
	}
	metrics, err := a.parseAdminMetrics(r, definition, values)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	groupsSpec, err := a.parseAdminGroupBy(r, definition, values)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	dateBounds, err := a.parseAdminDateBounds(r, definition, values)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	query, ok := a.scopedQuery(w, r, definition)
	if !ok {
		return
	}
	query.Sort, query.Offset, query.Limit = nil, 0, collections.MaxScanLimit

	ctx, cancel := context.WithTimeout(r.Context(), AggregateTimeout)
	defer cancel()

	var sumFields, avgFields, minFields, maxFields []Field
	seenField := func(list []Field, id string) bool {
		for _, f := range list {
			if f.ID == id {
				return true
			}
		}
		return false
	}
	for _, m := range metrics {
		switch m.fn {
		case collections.AggSum:
			if !seenField(sumFields, m.field.ID) {
				sumFields = append(sumFields, m.field)
			}
		case collections.AggAvg:
			if !seenField(avgFields, m.field.ID) {
				avgFields = append(avgFields, m.field)
			}
		case collections.AggMin:
			if !seenField(minFields, m.field.ID) {
				minFields = append(minFields, m.field)
			}
		case collections.AggMax:
			if !seenField(maxFields, m.field.ID) {
				maxFields = append(maxFields, m.field)
			}
		}
	}

	type tally struct {
		count     int
		sums      map[string]*big.Rat
		avgSums   map[string]*big.Rat
		avgCounts map[string]int64
		mins      map[string]*big.Rat
		maxs      map[string]*big.Rat
		keys      map[string]any
		sortKey   string
		singleKey any
	}
	newTally := func() *tally {
		t := &tally{
			sums:      make(map[string]*big.Rat, len(sumFields)),
			avgSums:   make(map[string]*big.Rat, len(avgFields)),
			avgCounts: make(map[string]int64, len(avgFields)),
			mins:      make(map[string]*big.Rat, len(minFields)),
			maxs:      make(map[string]*big.Rat, len(maxFields)),
		}
		for _, f := range sumFields {
			t.sums[f.ID] = new(big.Rat)
		}
		for _, f := range avgFields {
			t.avgSums[f.ID] = new(big.Rat)
		}
		return t
	}

	total, groups := newTally(), map[string]*tally{}
	scanned := 0
	for {
		records, err := a.Service.QueryRecords(ctx, definition.ID, query)
		if err != nil {
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
		for _, record := range records {
			if scanned++; scanned > MaxAggregateRecords {
				api.WriteError(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("more than %d records match; narrow the filters", MaxAggregateRecords), nil)
				return
			}
			if dateBounds.enabled && !dateBounds.matches(record) {
				continue
			}
			targets := []*tally{total}
			if len(groupsSpec) > 0 {
				sortKey, singleKey, keysMap := adminRecordGroupKey(groupsSpec, record)
				entry := groups[sortKey]
				if entry == nil {
					if len(groups) >= MaxAggregateGroups {
						api.WriteError(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("more than %d groups", MaxAggregateGroups), nil)
						return
					}
					entry = newTally()
					entry.sortKey = sortKey
					entry.singleKey = singleKey
					entry.keys = keysMap
					groups[sortKey] = entry
				}
				targets = append(targets, entry)
			}
			for _, target := range targets {
				target.count++
				for _, f := range sumFields {
					if number, ok := collections.ExactNumber(record.Data[f.ID]); ok {
						target.sums[f.ID].Add(target.sums[f.ID], number)
					}
				}
				for _, f := range avgFields {
					if number, ok := collections.ExactNumber(record.Data[f.ID]); ok {
						target.avgSums[f.ID].Add(target.avgSums[f.ID], number)
						target.avgCounts[f.ID]++
					}
				}
				for _, f := range minFields {
					if number, ok := collections.ExactNumber(record.Data[f.ID]); ok {
						if cur := target.mins[f.ID]; cur == nil || number.Cmp(cur) < 0 {
							target.mins[f.ID] = new(big.Rat).Set(number)
						}
					}
				}
				for _, f := range maxFields {
					if number, ok := collections.ExactNumber(record.Data[f.ID]); ok {
						if cur := target.maxs[f.ID]; cur == nil || number.Cmp(cur) > 0 {
							target.maxs[f.ID] = new(big.Rat).Set(number)
						}
					}
				}
			}
		}
		if len(records) < query.Limit {
			break
		}
		cursor := collections.NextCursor(query, records[len(records)-1])
		decoded, err := collections.DecodeCursor(cursor)
		if err != nil {
			writeServiceError(w, r, err, collections.Schema{})
			return
		}
		query.After = &decoded
	}

	renderGroup := func(t *tally, includeKey bool) aggregateGroup {
		g := aggregateGroup{Count: t.count}
		if includeKey {
			if len(groupsSpec) == 1 {
				g.Key = t.singleKey
			} else if len(groupsSpec) > 1 {
				g.Keys = t.keys
			}
		}
		if len(sumFields) > 0 {
			g.Sums = make(map[string]string, len(sumFields))
			for _, f := range sumFields {
				g.Sums[f.ID] = formatExact(t.sums[f.ID], f.Decimals)
			}
		}
		if len(avgFields) > 0 {
			g.Avgs = make(map[string]string, len(avgFields))
			for _, f := range avgFields {
				if n := t.avgCounts[f.ID]; n > 0 {
					avg := new(big.Rat).Quo(t.avgSums[f.ID], big.NewRat(n, 1))
					scale := collections.MaxDecimals
					if f.Decimals != nil {
						scale = *f.Decimals
					}
					g.Avgs[f.ID] = formatExact(collections.RoundHalfUp(avg, scale), f.Decimals)
				} else {
					g.Avgs[f.ID] = formatExact(new(big.Rat), f.Decimals)
				}
			}
		}
		if len(minFields) > 0 {
			g.Mins = make(map[string]string, len(minFields))
			for _, f := range minFields {
				if m := t.mins[f.ID]; m != nil {
					g.Mins[f.ID] = formatExact(m, f.Decimals)
				}
			}
		}
		if len(maxFields) > 0 {
			g.Maxs = make(map[string]string, len(maxFields))
			for _, f := range maxFields {
				if m := t.maxs[f.ID]; m != nil {
					g.Maxs[f.ID] = formatExact(m, f.Decimals)
				}
			}
		}
		return g
	}

	result := map[string]any{"total": renderGroup(total, false)}
	if len(groupsSpec) > 0 {
		keys := make([]string, 0, len(groups))
		for key := range groups {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		list := make([]aggregateGroup, 0, len(keys))
		for _, key := range keys {
			list = append(list, renderGroup(groups[key], true))
		}
		result["groups"] = list
	}
	api.WriteData(w, http.StatusOK, result, map[string]any{"scanned": scanned})
}

func (a AdminAPI) parseAdminMetrics(r *http.Request, definition Definition, values url.Values) ([]adminMetric, error) {
	var metrics []adminMetric
	if rawSum := strings.TrimSpace(values.Get("sum")); rawSum != "" {
		for _, id := range strings.FieldsFunc(rawSum, func(c rune) bool { return c == ',' }) {
			id = strings.TrimSpace(id)
			field, found := fieldByID(definition, id)
			if !found || field.Kind != "number" || len(metrics) >= maxAggregateSums || !a.fieldReadable(r, field) || a.lineRollupHidden(r, definition, field.ID) {
				return nil, errors.New("sum needs number fields of this type")
			}
			metrics = append(metrics, adminMetric{fn: collections.AggSum, field: field})
		}
	}
	if aggQuery, hasAgg, err := collections.ParseAggregateQuery(values); err != nil {
		return nil, err
	} else if hasAgg {
		for _, spec := range aggQuery.Aggregates {
			if len(metrics) >= maxAggregateSums {
				return nil, fmt.Errorf("at most %d metrics are allowed", maxAggregateSums)
			}
			if spec.Func == collections.AggCount {
				metrics = append(metrics, adminMetric{fn: collections.AggCount})
				continue
			}
			field, found := fieldByID(definition, spec.Field)
			if !found || field.Kind != "number" || !a.fieldReadable(r, field) || a.lineRollupHidden(r, definition, field.ID) {
				return nil, fmt.Errorf("%s needs number fields of this type", spec.Func)
			}
			metrics = append(metrics, adminMetric{fn: spec.Func, field: field})
		}
	}
	if len(metrics) == 0 {
		metrics = append(metrics, adminMetric{fn: collections.AggCount})
	}
	return metrics, nil
}

func (a AdminAPI) parseAdminGroupBy(r *http.Request, definition Definition, values url.Values) ([]adminGroupTarget, error) {
	rawGroup := strings.TrimSpace(values.Get("group_by"))
	rawTrunc := collections.DateTruncUnit(strings.ToLower(strings.TrimSpace(values.Get("date_trunc"))))
	if rawTrunc != "" && !collections.IsValidDateTrunc(rawTrunc) {
		return nil, fmt.Errorf("unsupported date_trunc unit %q", rawTrunc)
	}
	if rawGroup == "" {
		if rawTrunc != "" {
			return nil, errors.New("date_trunc requires group_by")
		}
		return nil, nil
	}
	// Reuse collections.ParseAggregateQuery's group_by parser by passing a synthetic aggregate=count.
	synthetic := url.Values{"aggregate": {"count"}, "group_by": {rawGroup}}
	if rawTrunc != "" {
		synthetic.Set("date_trunc", string(rawTrunc))
	}
	parsed, _, err := collections.ParseAggregateQuery(synthetic)
	if err != nil {
		return nil, err
	}
	specs := parsed.EffectiveGroupBy()
	if len(specs) > collections.MaxGroupByFields {
		return nil, fmt.Errorf("at most %d group_by fields are allowed", collections.MaxGroupByFields)
	}
	targets := make([]adminGroupTarget, 0, len(specs))
	for _, spec := range specs {
		if spec.Field == collections.SortCreatedAt || spec.Field == collections.SortUpdatedAt {
			targets = append(targets, adminGroupTarget{spec: spec, isSystem: true})
			continue
		}
		field, found := fieldByID(definition, spec.Field)
		if !found || field.Many || !field.Filterable || !a.fieldReadable(r, field) || a.lineRollupHidden(r, definition, field.ID) || !groupable(field.Kind) {
			return nil, errors.New("group_by needs a filterable text, select, boolean, date or single relation field of this type")
		}
		if spec.DateTrunc != "" && field.Kind != "date" && field.Kind != "datetime" {
			return nil, fmt.Errorf("date_trunc requires a date or datetime field (%q is %s)", field.ID, field.Kind)
		}
		targets = append(targets, adminGroupTarget{spec: spec, field: field})
	}
	return targets, nil
}

func adminRecordGroupKey(targets []adminGroupTarget, record collections.Record) (string, any, map[string]any) {
	keysMap := make(map[string]any, len(targets))
	sortParts := make([]string, len(targets))
	var singleKey any
	for i, target := range targets {
		var raw any
		switch target.spec.Field {
		case collections.SortCreatedAt:
			if !record.CreatedAt.IsZero() {
				raw = record.CreatedAt.UTC().Format(time.RFC3339)
			}
		case collections.SortUpdatedAt:
			if !record.UpdatedAt.IsZero() {
				raw = record.UpdatedAt.UTC().Format(time.RFC3339)
			}
		default:
			raw = record.Data[target.spec.Field]
		}
		keyVal := groupKey(raw)
		if target.spec.DateTrunc != "" {
			keyVal = truncateDateKey(fmt.Sprint(keyVal), target.spec.DateTrunc)
		}
		if i == 0 {
			singleKey = keyVal
		}
		alias := target.spec.Alias
		if alias == "" {
			alias = target.spec.Field
		}
		keysMap[alias] = keyVal
		sortParts[i] = fmt.Sprint(keyVal)
	}
	return strings.Join(sortParts, "\x00"), singleKey, keysMap
}

func truncateDateKey(raw string, unit collections.DateTruncUnit) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var parsed time.Time
	var ok bool
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			parsed = t.UTC()
			ok = true
			break
		}
	}
	if !ok {
		return ""
	}
	switch unit {
	case collections.TruncHour:
		return parsed.Format("2006-01-02T15:00:00Z")
	case collections.TruncDay:
		return parsed.Format("2006-01-02")
	case collections.TruncWeek:
		offset := (int(parsed.Weekday()) + 6) % 7
		return parsed.AddDate(0, 0, -offset).Format("2006-01-02")
	case collections.TruncMonth:
		return fmt.Sprintf("%04d-%02d-01", parsed.Year(), parsed.Month())
	case collections.TruncQuarter:
		qMonth := ((int(parsed.Month())-1)/3)*3 + 1
		return fmt.Sprintf("%04d-%02d-01", parsed.Year(), qMonth)
	case collections.TruncYear:
		return fmt.Sprintf("%04d-01-01", parsed.Year())
	default:
		return ""
	}
}

func fieldByID(definition Definition, id string) (Field, bool) {
	for _, field := range definition.Fields {
		if field.ID == id {
			return field, true
		}
	}
	return Field{}, false
}

func groupable(kind string) bool {
	switch kind {
	case "text", "select", "boolean", "date", "datetime", "relation":
		return true
	}
	return false
}

// groupKey turns a stored value into a comparable key; unset values group
// under "".
func groupKey(value any) any {
	switch typed := value.(type) {
	case string, bool:
		return typed
	case nil:
		return ""
	default:
		return fmt.Sprint(typed)
	}
}

// formatExact renders an exact decimal with the field's decimals, or, for plain
// numbers, with as many places as needed (at most collections.MaxDecimals).
func formatExact(value *big.Rat, decimals *int) string {
	if decimals != nil {
		return value.FloatString(*decimals)
	}
	text := value.FloatString(collections.MaxDecimals)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text
}

type aggregateDateBounds struct {
	enabled  bool
	field    string
	isSystem bool
	from     *time.Time
	to       *time.Time
}

func (b aggregateDateBounds) matches(record collections.Record) bool {
	if !b.enabled {
		return true
	}
	var ts time.Time
	var ok bool
	switch b.field {
	case collections.SortCreatedAt:
		if !record.CreatedAt.IsZero() {
			ts = record.CreatedAt.UTC()
			ok = true
		}
	case collections.SortUpdatedAt:
		if !record.UpdatedAt.IsZero() {
			ts = record.UpdatedAt.UTC()
			ok = true
		}
	default:
		ts, ok = parseAggregateTimestamp(fmt.Sprint(record.Data[b.field]), false)
	}
	if !ok {
		return false
	}
	if b.from != nil && ts.Before(*b.from) {
		return false
	}
	if b.to != nil && ts.After(*b.to) {
		return false
	}
	return true
}

func (a AdminAPI) parseAdminDateBounds(r *http.Request, definition Definition, values url.Values) (aggregateDateBounds, error) {
	rawFrom := strings.TrimSpace(values.Get("from"))
	rawTo := strings.TrimSpace(values.Get("to"))
	dateField := strings.TrimSpace(values.Get("date_field"))
	if rawFrom == "" && rawTo == "" {
		return aggregateDateBounds{}, nil
	}
	if dateField == "" {
		dateField = collections.SortCreatedAt
	}
	bounds := aggregateDateBounds{enabled: true, field: dateField}
	switch dateField {
	case collections.SortCreatedAt, collections.SortUpdatedAt:
		bounds.isSystem = true
	default:
		field, found := fieldByID(definition, dateField)
		if !found || (field.Kind != "date" && field.Kind != "datetime") || !a.fieldReadable(r, field) || a.lineRollupHidden(r, definition, field.ID) {
			return aggregateDateBounds{}, errors.New("date_field must be created_at, updated_at, or a readable date/datetime field")
		}
	}
	if rawFrom != "" {
		t, ok := parseAggregateTimestamp(rawFrom, false)
		if !ok {
			return aggregateDateBounds{}, fmt.Errorf("invalid from timestamp %q", rawFrom)
		}
		bounds.from = &t
	}
	if rawTo != "" {
		t, ok := parseAggregateTimestamp(rawTo, true)
		if !ok {
			return aggregateDateBounds{}, fmt.Errorf("invalid to timestamp %q", rawTo)
		}
		bounds.to = &t
	}
	if bounds.from != nil && bounds.to != nil && bounds.from.After(*bounds.to) {
		return aggregateDateBounds{}, errors.New("from must not be after to")
	}
	return bounds, nil
}

func parseAggregateTimestamp(raw string, endOfDay bool) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "<nil>" {
		return time.Time{}, false
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		if endOfDay {
			return t.UTC().Add(24*time.Hour - time.Nanosecond), true
		}
		return t.UTC(), true
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// scopedQuery builds the query of a bulk read (aggregate, export) from the
// list parameters and applies field permissions and row access. It answers
// the error itself and reports false.
func (a AdminAPI) scopedQuery(w http.ResponseWriter, r *http.Request, definition Definition) (collections.Query, bool) {
	values := r.URL.Query()
	query, err := parsePublicQuery(values, definition)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return query, false
	}
	if status := values.Get("status"); status != "" {
		if !definition.Drafts || (status != StatusDraft && status != StatusPublished) {
			api.WriteError(w, r, http.StatusBadRequest, "invalid list query", nil)
			return query, false
		}
		query.Where = append(query.Where, collections.Condition{Field: StatusField, Op: collections.Equals, Value: status})
	}
	if err := a.checkFilters(r, definition, query); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return query, false
	}
	if subject, restricted := a.restriction(r, definition); restricted {
		if subject == "" {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return query, false
		}
		query.Where = append(query.Where, collections.Condition{Field: definition.Access.Owner, Op: collections.Equals, Value: subject})
	}
	query.Sort, query.Offset, query.Limit = nil, 0, collections.MaxScanLimit
	return query, true
}

// eachRecord visits every record matching query in pages of 100, stopping
// at limit records (reported as errTooMany).
func (a AdminAPI) eachRecord(r *http.Request, typeID string, query collections.Query, limit int, visit func(collections.Record) error) error {
	seen := 0
	for {
		records, err := a.Service.QueryRecords(r.Context(), typeID, query)
		if err != nil {
			return err
		}
		for _, record := range records {
			if seen++; seen > limit {
				return errTooMany
			}
			if err := visit(record); err != nil {
				return err
			}
		}
		if len(records) < query.Limit {
			return nil
		}
		cursor, err := collections.DecodeCursor(collections.NextCursor(query, records[len(records)-1]))
		if err != nil {
			return err
		}
		query.After = &cursor
	}
}

var errTooMany = errors.New("too many records")
