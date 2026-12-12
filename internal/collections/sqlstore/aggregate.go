package sqlstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
)

const sqliteAggregateScale = 8

func (s Store) AggregateRecords(ctx context.Context, collectionID string, query collections.AggregateQuery) ([]map[string]any, error) {
	if len(query.Aggregates) == 0 {
		return nil, fmt.Errorf("%w: no aggregates specified", collections.ErrInvalidQuery)
	}
	if len(query.EffectiveGroupBy()) > collections.MaxGroupByFields {
		return nil, fmt.Errorf("%w: at most %d group_by fields are allowed", collections.ErrInvalidQuery, collections.MaxGroupByFields)
	}

	var result []map[string]any
	err := s.within(ctx, func(tx Store) error {
		tenantID, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		if tx.Dialect == database.SQLite {
			result, err = tx.aggregateSQLiteExact(ctx, tenantID, collectionID, query)
			return err
		}

		statement, args, err := buildAggregateQuery(tx.Dialect, tenantID, collectionID, query)
		if err != nil {
			return err
		}
		rows, err := tx.rows(ctx, statement, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		cols, err := rows.Columns()
		if err != nil {
			return err
		}

		groupSpecs := query.EffectiveGroupBy()
		for rows.Next() {
			scanDest := make([]any, len(cols))
			scanPointers := make([]any, len(cols))
			for i := range scanDest {
				scanPointers[i] = &scanDest[i]
			}
			if err := rows.Scan(scanPointers...); err != nil {
				return err
			}
			rowMap := make(map[string]any, len(cols))
			groupMap := make(map[string]any, len(groupSpecs))
			for i, col := range cols {
				val := scanDest[i]
				if b, ok := val.([]byte); ok {
					val = string(b)
				}
				isGroup := false
				for _, g := range groupSpecs {
					alias := g.Alias
					if alias == "" {
						alias = g.Field
					}
					if col == alias {
						groupMap[alias] = val
						isGroup = true
						break
					}
				}
				if !isGroup {
					rowMap[col] = val
				}
			}
			if len(groupSpecs) > 0 {
				rowMap["group"] = groupMap
			}
			result = append(result, rowMap)
		}
		return rows.Err()
	})
	return result, err
}

// aggregateSQLiteExact filters matching rows in SQLite with tenant_id and
// access rules pushed down to SQL, then computes exact decimal aggregates
// using *big.Rat so SQLite never introduces float64 rounding drift.
func (s Store) aggregateSQLiteExact(ctx context.Context, tenantID, collectionID string, query collections.AggregateQuery) ([]map[string]any, error) {
	b := &queryBuilder{dialect: s.Dialect}
	var sql strings.Builder
	sql.WriteString("SELECT data_json, created_at, updated_at FROM hydro_collection_records WHERE tenant_id = " + b.param(tenantID) + " AND collection_id = " + b.param(collectionID))
	if err := appendAggregateFilters(&sql, b, query); err != nil {
		return nil, err
	}

	rows, err := s.rows(ctx, sql.String(), b.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	groupSpecs := query.EffectiveGroupBy()
	for _, g := range groupSpecs {
		if !validFieldID(g.Field) {
			return nil, collections.ErrInvalidQuery
		}
		if g.DateTrunc != "" && !collections.IsValidDateTrunc(g.DateTrunc) {
			return nil, collections.ErrInvalidQuery
		}
	}
	for _, agg := range query.Aggregates {
		if agg.Field != "" && !validFieldID(agg.Field) {
			return nil, collections.ErrInvalidQuery
		}
		if agg.Alias == "" || !validFieldID(agg.Alias) {
			return nil, collections.ErrInvalidQuery
		}
	}

	type acc struct {
		count int64
		sums  map[string]*big.Rat
		nums  map[string]int64
		mins  map[string]*big.Rat
		maxs  map[string]*big.Rat
		group map[string]any
	}
	newAcc := func(grp map[string]any) *acc {
		return &acc{
			sums:  make(map[string]*big.Rat),
			nums:  make(map[string]int64),
			mins:  make(map[string]*big.Rat),
			maxs:  make(map[string]*big.Rat),
			group: grp,
		}
	}

	buckets := make(map[string]*acc)
	for rows.Next() {
		var raw []byte
		var created, updated string
		if err := rows.Scan(&raw, &created, &updated); err != nil {
			return nil, err
		}
		var data map[string]any
		if json.Unmarshal(raw, &data) != nil {
			return nil, errors.New("stored collection record is invalid")
		}

		grpKey, grpMap := buildSQLiteGroupKey(groupSpecs, data, created, updated)
		entry := buckets[grpKey]
		if entry == nil {
			entry = newAcc(grpMap)
			buckets[grpKey] = entry
		}
		entry.count++

		for _, agg := range query.Aggregates {
			if agg.Func == collections.AggCount {
				continue
			}
			rat, ok := collections.ExactNumber(data[agg.Field])
			if !ok {
				continue
			}
			switch agg.Func {
			case collections.AggSum, collections.AggAvg:
				cur := entry.sums[agg.Alias]
				if cur == nil {
					cur = new(big.Rat)
					entry.sums[agg.Alias] = cur
				}
				cur.Add(cur, rat)
				entry.nums[agg.Alias]++
			case collections.AggMin:
				cur := entry.mins[agg.Alias]
				if cur == nil || rat.Cmp(cur) < 0 {
					entry.mins[agg.Alias] = new(big.Rat).Set(rat)
				}
			case collections.AggMax:
				cur := entry.maxs[agg.Alias]
				if cur == nil || rat.Cmp(cur) > 0 {
					entry.maxs[agg.Alias] = new(big.Rat).Set(rat)
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Without group_by, SQL aggregates always return one summary row even on 0 matching records.
	if len(groupSpecs) == 0 && len(buckets) == 0 {
		buckets[""] = newAcc(nil)
	}

	keys := make([]string, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	result := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		entry := buckets[k]
		rowMap := make(map[string]any, len(query.Aggregates)+1)
		if len(groupSpecs) > 0 {
			rowMap["group"] = entry.group
		}
		for _, agg := range query.Aggregates {
			switch agg.Func {
			case collections.AggCount:
				rowMap[agg.Alias] = entry.count
			case collections.AggSum:
				if sum := entry.sums[agg.Alias]; sum != nil {
					rowMap[agg.Alias] = formatDecimalRat(sum)
				} else {
					rowMap[agg.Alias] = "0"
				}
			case collections.AggAvg:
				if n := entry.nums[agg.Alias]; n > 0 {
					avg := new(big.Rat).Quo(entry.sums[agg.Alias], big.NewRat(n, 1))
					rounded := collections.RoundHalfUp(avg, sqliteAggregateScale)
					rowMap[agg.Alias] = formatDecimalRat(rounded)
				} else {
					rowMap[agg.Alias] = "0"
				}
			case collections.AggMin:
				if m := entry.mins[agg.Alias]; m != nil {
					rowMap[agg.Alias] = formatDecimalRat(m)
				} else {
					rowMap[agg.Alias] = nil
				}
			case collections.AggMax:
				if m := entry.maxs[agg.Alias]; m != nil {
					rowMap[agg.Alias] = formatDecimalRat(m)
				} else {
					rowMap[agg.Alias] = nil
				}
			}
		}
		result = append(result, rowMap)
	}
	return result, nil
}

func formatDecimalRat(r *big.Rat) string {
	text := r.FloatString(sqliteAggregateScale)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	if text == "-0" {
		return "0"
	}
	return text
}

func buildSQLiteGroupKey(specs []collections.GroupBySpec, data map[string]any, created, updated string) (string, map[string]any) {
	if len(specs) == 0 {
		return "", nil
	}
	grpMap := make(map[string]any, len(specs))
	parts := make([]string, len(specs))
	for i, g := range specs {
		alias := g.Alias
		if alias == "" {
			alias = g.Field
		}
		var raw any
		switch g.Field {
		case collections.SortCreatedAt:
			raw = created
		case collections.SortUpdatedAt:
			raw = updated
		default:
			raw = data[g.Field]
		}
		if g.DateTrunc != "" && raw != nil {
			raw = truncateTimestampString(fmt.Sprint(raw), g.DateTrunc)
		}
		grpMap[alias] = raw
		if raw == nil {
			parts[i] = "\x00nil"
		} else {
			parts[i] = fmt.Sprintf("%T:%v", raw, raw)
		}
	}
	return strings.Join(parts, "\x01"), grpMap
}

func truncateTimestampString(raw string, unit collections.DateTruncUnit) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var parsed time.Time
	var ok bool
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			parsed = t.UTC()
			ok = true
			break
		}
	}
	if !ok {
		return nil
	}
	switch unit {
	case collections.TruncHour:
		return parsed.Format("2006-01-02T15:00:00Z")
	case collections.TruncDay:
		return parsed.Format("2006-01-02")
	case collections.TruncWeek:
		offset := (int(parsed.Weekday()) + 6) % 7 // Monday = 0
		monday := parsed.AddDate(0, 0, -offset)
		return monday.Format("2006-01-02")
	case collections.TruncMonth:
		return fmt.Sprintf("%04d-%02d-01", parsed.Year(), parsed.Month())
	case collections.TruncQuarter:
		qMonth := ((int(parsed.Month())-1)/3)*3 + 1
		return fmt.Sprintf("%04d-%02d-01", parsed.Year(), qMonth)
	case collections.TruncYear:
		return fmt.Sprintf("%04d-01-01", parsed.Year())
	default:
		return nil
	}
}

func buildAggregateQuery(dialect database.Dialect, tenantID, collectionID string, query collections.AggregateQuery) (string, []any, error) {
	b := &queryBuilder{dialect: dialect}
	var selectParts []string
	groupSpecs := query.EffectiveGroupBy()

	// 1. Group By expressions in SELECT
	groupExprs := make([]string, 0, len(groupSpecs))
	for _, g := range groupSpecs {
		if !validFieldID(g.Field) {
			return "", nil, collections.ErrInvalidQuery
		}
		alias := g.Alias
		if alias == "" {
			alias = g.Field
		}
		if !validFieldID(alias) {
			return "", nil, collections.ErrInvalidQuery
		}
		expr, err := groupBySQLExpr(b, g)
		if err != nil {
			return "", nil, err
		}
		selectParts = append(selectParts, expr+" AS "+alias)
		groupExprs = append(groupExprs, expr)
	}

	// 2. Aggregate expressions in SELECT
	for _, agg := range query.Aggregates {
		if agg.Field != "" && !validFieldID(agg.Field) {
			return "", nil, collections.ErrInvalidQuery
		}
		if agg.Alias == "" || !validFieldID(agg.Alias) {
			return "", nil, collections.ErrInvalidQuery
		}
		var expr string
		switch agg.Func {
		case collections.AggCount:
			expr = "COUNT(*)"
		case collections.AggSum:
			switch dialect {
			case database.Postgres:
				expr = "COALESCE(SUM((" + b.text(agg.Field) + ")::numeric), 0)"
			default: // MySQL
				expr = "COALESCE(SUM(CAST(" + b.text(agg.Field) + " AS DECIMAL(24,8))), 0)"
			}
		case collections.AggAvg:
			switch dialect {
			case database.Postgres:
				expr = "COALESCE(AVG((" + b.text(agg.Field) + ")::numeric), 0)"
			default: // MySQL
				expr = "COALESCE(AVG(CAST(" + b.text(agg.Field) + " AS DECIMAL(24,8))), 0)"
			}
		case collections.AggMin:
			switch dialect {
			case database.Postgres:
				expr = "MIN((" + b.text(agg.Field) + ")::numeric)"
			default: // MySQL
				expr = "MIN(CAST(" + b.text(agg.Field) + " AS DECIMAL(24,8)))"
			}
		case collections.AggMax:
			switch dialect {
			case database.Postgres:
				expr = "MAX((" + b.text(agg.Field) + ")::numeric)"
			default: // MySQL
				expr = "MAX(CAST(" + b.text(agg.Field) + " AS DECIMAL(24,8)))"
			}
		default:
			return "", nil, fmt.Errorf("%w: unknown aggregate function %q", collections.ErrInvalidQuery, agg.Func)
		}
		selectParts = append(selectParts, expr+" AS "+agg.Alias)
	}

	var sql strings.Builder
	sql.WriteString("SELECT " + strings.Join(selectParts, ", ") + " FROM hydro_collection_records WHERE tenant_id = " + b.param(tenantID) + " AND collection_id = " + b.param(collectionID))
	if err := appendAggregateFilters(&sql, b, query); err != nil {
		return "", nil, err
	}

	if len(groupExprs) > 0 {
		sql.WriteString(" GROUP BY " + strings.Join(groupExprs, ", "))
		sql.WriteString(" ORDER BY " + strings.Join(groupExprs, ", "))
	}

	return sql.String(), b.args, nil
}

func appendAggregateFilters(sql *strings.Builder, b *queryBuilder, query collections.AggregateQuery) error {
	for _, cond := range query.Where {
		clause, err := b.condition(cond)
		if err != nil {
			return err
		}
		sql.WriteString(" AND " + clause)
	}
	if len(query.AnyOf) > 0 {
		clauses := make([]string, 0, len(query.AnyOf))
		for _, condition := range query.AnyOf {
			clause, err := b.condition(condition)
			if err != nil {
				return err
			}
			clauses = append(clauses, clause)
		}
		sql.WriteString(" AND (" + strings.Join(clauses, " OR ") + ")")
	}
	if query.AccessRule != "" {
		clause, err := collections.CompileAccessRuleToSQL(b.dialect, query.AccessRule, query.AuthContext, b.param, b.text)
		if err != nil {
			return err
		}
		sql.WriteString(" AND (" + clause + ")")
	}
	return nil
}

func groupBySQLExpr(b *queryBuilder, g collections.GroupBySpec) (string, error) {
	var rawExpr string
	switch g.Field {
	case collections.SortCreatedAt:
		rawExpr = "created_at"
	case collections.SortUpdatedAt:
		rawExpr = "updated_at"
	default:
		rawExpr = b.text(g.Field)
	}
	if g.DateTrunc == "" {
		return rawExpr, nil
	}
	if !collections.IsValidDateTrunc(g.DateTrunc) {
		return "", fmt.Errorf("%w: unsupported date_trunc unit %q", collections.ErrInvalidQuery, g.DateTrunc)
	}
	switch b.dialect {
	case database.Postgres:
		tsExpr := rawExpr
		if g.Field != collections.SortCreatedAt && g.Field != collections.SortUpdatedAt {
			tsExpr = "(" + rawExpr + ")::timestamptz"
		}
		format := "YYYY-MM-DD"
		if g.DateTrunc == collections.TruncHour {
			format = `YYYY-MM-DD"T"HH24:00:00"Z"`
		}
		return "to_char(date_trunc('" + string(g.DateTrunc) + "', " + tsExpr + " AT TIME ZONE 'UTC'), '" + format + "')", nil
	case database.MySQL:
		switch g.DateTrunc {
		case collections.TruncHour:
			return "DATE_FORMAT(" + rawExpr + ", '%Y-%m-%dT%H:00:00Z')", nil
		case collections.TruncDay:
			return "DATE_FORMAT(" + rawExpr + ", '%Y-%m-%d')", nil
		case collections.TruncWeek:
			return "DATE_FORMAT(DATE_SUB(DATE(" + rawExpr + "), INTERVAL WEEKDAY(" + rawExpr + ") DAY), '%Y-%m-%d')", nil
		case collections.TruncMonth:
			return "DATE_FORMAT(" + rawExpr + ", '%Y-%m-01')", nil
		case collections.TruncQuarter:
			return "CONCAT(YEAR(" + rawExpr + "), '-', LPAD(((QUARTER(" + rawExpr + ") - 1) * 3 + 1), 2, '0'), '-01')", nil
		case collections.TruncYear:
			return "DATE_FORMAT(" + rawExpr + ", '%Y-01-01')", nil
		}
	}
	return "", fmt.Errorf("%w: unsupported date_trunc dialect", collections.ErrInvalidQuery)
}
