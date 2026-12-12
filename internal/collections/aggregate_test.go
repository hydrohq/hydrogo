package collections

import (
	"errors"
	"net/url"
	"testing"
)

func TestParseAndValidateAggregateQuery(t *testing.T) {
	schema := Schema{
		ID:    "orders",
		Label: "Orders",
		Fields: []Field{
			{ID: "category", Label: "Category", Kind: Text},
			{ID: "stage", Label: "Stage", Kind: Select, Options: []string{"lead", "won"}},
			{ID: "amount", Label: "Amount", Kind: Number},
			{ID: "ordered_at", Label: "Ordered At", Kind: DateTime},
			{ID: "tags", Label: "Tags", Kind: MultiSelect, Options: []string{"a", "b"}},
		},
	}

	t.Run("valid metrics, two group_by, date_trunc", func(t *testing.T) {
		vals := url.Values{
			"aggregate": {"count,sum:amount,avg(amount),min:amount,max(amount)"},
			"group_by":  {"category,date_trunc(month,ordered_at)"},
		}
		q, ok, err := ParseAggregateQuery(vals)
		if err != nil || !ok {
			t.Fatalf("ParseAggregateQuery: ok=%v err=%v", ok, err)
		}
		checked, err := schema.ValidateAggregateQuery(q)
		if err != nil {
			t.Fatalf("ValidateAggregateQuery: %v", err)
		}
		if len(checked.Aggregates) != 5 {
			t.Fatalf("expected 5 aggregates, got %d", len(checked.Aggregates))
		}
		groups := checked.EffectiveGroupBy()
		if len(groups) != 2 || groups[0].Field != "category" || groups[1].Field != "ordered_at" || groups[1].DateTrunc != TruncMonth {
			t.Fatalf("unexpected group_by: %+v", groups)
		}
	})

	t.Run("fail-closed on injection, unknown fields, bad funcs, >2 group_by", func(t *testing.T) {
		cases := []url.Values{
			{"aggregate": {"drop_table(amount)"}},
			{"aggregate": {"sum(amount; DROP TABLE users)"}},
			{"aggregate": {"sum(unknown_field)"}},
			{"aggregate": {"sum(category)"}},
			{"aggregate": {"count"}, "group_by": {"category,stage,ordered_at"}},
			{"aggregate": {"count"}, "group_by": {"amount"}},
			{"aggregate": {"count"}, "group_by": {"tags"}},
			{"aggregate": {"count"}, "group_by": {"category"}, "date_trunc": {"second"}},
			{"aggregate": {"count"}, "group_by": {"date_trunc(day,category)"}},
			{"aggregate": {"count"}, "group_by": {"category;1=1"}},
		}
		for i, vals := range cases {
			q, ok, err := ParseAggregateQuery(vals)
			if err != nil {
				continue
			}
			if !ok {
				t.Fatalf("case %d: expected ok or error, got ok=false", i)
			}
			if _, err := schema.ValidateAggregateQuery(q); !errors.Is(err, ErrInvalidQuery) {
				t.Fatalf("case %d (%v): expected ErrInvalidQuery, got %v", i, vals, err)
			}
		}
	})
}
