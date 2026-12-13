package sqlstore

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
)

// CountMatches counts the records matching each condition group in one
// statement: a conditional aggregation over the rows that pass base (tenant
// scope, filters and access rule). No records are loaded, so counting N saved
// tabs is still one round trip.
func (s Store) CountMatches(ctx context.Context, collectionID string, base collections.Query, groups []collections.MatchCountGroup) ([]int, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	var result []int
	err := s.within(ctx, func(tx Store) error {
		tenantID, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		statement, args, err := buildCountQuery(tx.Dialect, tenantID, collectionID, base, groups)
		if err != nil {
			return err
		}
		rows, err := tx.rows(ctx, statement, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				return err
			}
			return collections.ErrInvalidQuery
		}
		scanned := make([]any, len(groups))
		destinations := make([]any, len(groups))
		for index := range scanned {
			destinations[index] = &scanned[index]
		}
		if err := rows.Scan(destinations...); err != nil {
			return err
		}
		result = make([]int, len(scanned))
		for index, value := range scanned {
			result[index] = countValue(value)
		}
		return rows.Err()
	})
	return result, err
}

// buildCountQuery renders one SELECT with a COALESCE(SUM(CASE WHEN ...)) per
// group. Field IDs and values only travel as bound arguments, like every other
// generated statement.
func buildCountQuery(dialect database.Dialect, tenantID, collectionID string, base collections.Query, groups []collections.MatchCountGroup) (string, []any, error) {
	b := &queryBuilder{dialect: dialect}
	selects := make([]string, 0, len(groups))
	for index, group := range groups {
		clause, err := countGroupClause(b, group)
		if err != nil {
			return "", nil, err
		}
		// SUM is NULL when no row matches at all: COALESCE keeps the count 0.
		selects = append(selects, "COALESCE(SUM(CASE WHEN "+clause+" THEN 1 ELSE 0 END), 0) AS c"+strconv.Itoa(index))
	}
	var sql strings.Builder
	sql.WriteString("SELECT " + strings.Join(selects, ", ") + " FROM hydro_collection_records WHERE tenant_id = " + b.param(tenantID))
	sql.WriteString(" AND collection_id = " + b.param(collectionID))
	for _, condition := range base.Where {
		clause, err := b.condition(condition)
		if err != nil {
			return "", nil, err
		}
		sql.WriteString(" AND " + clause)
	}
	if base.AccessRule != "" {
		clause, err := collections.CompileAccessRuleToSQL(b.dialect, base.AccessRule, base.AuthContext, b.param, b.text)
		if err != nil {
			return "", nil, err
		}
		sql.WriteString(" AND (" + clause + ")")
	}
	return sql.String(), b.args, nil
}

// countGroupClause combines one group's conditions; an empty group matches
// every record in scope.
func countGroupClause(b *queryBuilder, group collections.MatchCountGroup) (string, error) {
	clauses := make([]string, 0, len(group.Where)+1)
	for _, condition := range group.Where {
		clause, err := b.condition(condition)
		if err != nil {
			return "", err
		}
		clauses = append(clauses, clause)
	}
	if len(group.AnyOf) > 0 {
		anyOf := make([]string, 0, len(group.AnyOf))
		for _, condition := range group.AnyOf {
			clause, err := b.condition(condition)
			if err != nil {
				return "", err
			}
			anyOf = append(anyOf, clause)
		}
		clauses = append(clauses, "("+strings.Join(anyOf, " OR ")+")")
	}
	if len(clauses) == 0 {
		return "1 = 1", nil
	}
	return "(" + strings.Join(clauses, " AND ") + ")", nil
}

// countValue reads a conditional count from any driver it comes back as:
// integer, float or decimal text (MySQL returns DECIMAL as bytes).
func countValue(value any) int {
	switch typed := value.(type) {
	case int64:
		if typed > int64(math.MaxInt) {
			return math.MaxInt
		}
		if typed < int64(math.MinInt) {
			return math.MinInt
		}
		return int(typed)
	case int:
		return typed
	case int32:
		return int(typed)
	case uint64:
		if typed > math.MaxInt64 {
			return math.MaxInt
		}
		return int(int64(typed))
	case float64:
		return int(typed)
	case []byte:
		return parseCount(string(typed))
	case string:
		return parseCount(typed)
	default:
		return 0
	}
}

func parseCount(raw string) int {
	if integer, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
		return integer
	}
	if number, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil {
		return int(number)
	}
	return 0
}
