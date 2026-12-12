package workflows_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/workflows"
)

func TestEvalConditionOperatorsAndTruthiness(t *testing.T) {
	vars := map[string]any{
		"event": map[string]any{
			"total_cents": json.Number("50000"),
			"currency":    "TRY",
			"vip":         true,
			"discount":    0,
			"negative":    -5,
			"note":        "express VIP delivery",
			"tags":        []string{"vip", "priority"},
			"codes":       []any{10, "promo"},
			"empty":       "   ",
			"nothing":     nil,
		},
		"steps": map[string]any{
			"enrich": map[string]any{
				"skipped": true,
				"score":   85.5,
			},
		},
	}

	cases := []struct {
		name string
		expr string
		want bool
	}{
		{name: "empty matches", expr: "", want: true},
		{name: "whitespace matches", expr: "   ", want: true},
		{name: "gte numeric json.Number", expr: "event.total_cents >= 50000", want: true},
		{name: "gt numeric false", expr: "event.total_cents > 50000", want: false},
		{name: "float compare", expr: "steps.enrich.score > 85 && steps.enrich.score < 86", want: true},
		{name: "negative number", expr: "event.negative == -5 && event.negative < 0", want: true},
		{name: "single quoted string", expr: "event.currency == 'TRY'", want: true},
		{name: "double quoted string neq", expr: `event.currency != "USD"`, want: true},
		{name: "mustache path syntax", expr: "{{ event.total_cents }} == 50000 && {{ steps.enrich.skipped }}", want: true},
		{name: "logical precedence and grouping", expr: "(event.currency == 'USD' || event.vip == true) && !event.discount", want: true},
		{name: "contains string", expr: "event.note contains 'VIP'", want: true},
		{name: "contains string miss", expr: "event.note contains 'standard'", want: false},
		{name: "contains string slice", expr: "event.tags contains 'priority'", want: true},
		{name: "contains any slice numeric", expr: "event.codes contains 10", want: true},
		{name: "contains any slice string", expr: `event.codes contains "promo"`, want: true},
		{name: "null check", expr: "event.nothing == null && event.missing == nil", want: true},
		{name: "missing path falsy", expr: "event.does.not.exist", want: false},
		{name: "missing path ordering false", expr: "event.does.not.exist > 0", want: false},
		{name: "blank string falsy", expr: "event.empty", want: false},
		{name: "lexicographic string order", expr: `event.currency >= "TRY"`, want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := workflows.EvalCondition(tc.expr, vars)
			if err != nil {
				t.Fatalf("EvalCondition(%q) error: %v", tc.expr, err)
			}
			if got != tc.want {
				t.Fatalf("EvalCondition(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}
}

func TestValidateConditionRejectsInvalidExpressions(t *testing.T) {
	invalid := []string{
		`event.total === 100`,
		`(event.vip == true`,
		`event.vip == true)`,
		`event.name == "unterminated`,
		`event.total >= `,
		`&& event.vip`,
		`event..bad == 1`,
		`{{ }} == 1`,
		`event.vip == true extra`,
		strings.Repeat("(", 20) + "true" + strings.Repeat(")", 20),
		strings.Repeat("a", 600) + " == 1",
	}
	for _, expr := range invalid {
		if err := workflows.ValidateCondition(expr); err == nil {
			t.Fatalf("expected ValidateCondition(%q) to fail", expr)
		}
	}

	def := workflows.Definition{
		ID:      "cond-bad",
		Trigger: workflows.Trigger{Manual: true},
		Steps: []workflows.Step{
			{
				ID:      "notify",
				Action:  "go.handler",
				Handler: "noop",
				When:    "event.total >= ",
			},
		},
	}
	if err := def.Validate(); err == nil {
		t.Fatal("expected Definition.Validate to reject invalid when expression")
	}

	def.Steps[0].When = "event.total >= 50000"
	if err := def.Validate(); err != nil {
		t.Fatalf("expected valid Definition.Validate, got %v", err)
	}
}
