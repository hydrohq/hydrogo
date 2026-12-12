package collections

import (
	"context"
	"errors"
	"testing"
)

func actionSchema() Schema {
	return Schema{
		ID:    "orders",
		Label: "Orders",
		Fields: []Field{
			{ID: "status", Label: "Status", Kind: Select, Options: []string{"draft", "approved", "void"}},
			{ID: "note", Label: "Note", Kind: Text},
		},
		States: &StateMachine{
			Field:   "status",
			Initial: "draft",
			Transitions: []Transition{
				{From: "draft", To: "approved", Permission: "order.approve", Inputs: []ActionInput{
					{ID: "comment", Label: "Comment", Kind: ActionInputText, Required: true, MaxLength: 200},
				}},
				{From: "approved", To: "void", Inputs: []ActionInput{
					{ID: "reason", Label: "Reason", Kind: ActionInputSelect, Required: true, Options: []string{"duplicate", "error"}},
				}},
			},
		},
		Actions: []Action{
			{
				ID: "notify", Label: "Notify", Scope: ActionScopeRecord, Permission: "order.notify",
				When: "status == 'draft'", Workflow: "order_notify",
				Inputs: []ActionInput{
					{ID: "message", Label: "Message", Kind: ActionInputText, Required: true, MaxLength: 10},
					{ID: "priority", Label: "Priority", Kind: ActionInputSelect, Options: []string{"low", "high"}},
				},
			},
			{ID: "archive", Label: "Archive", Scope: ActionScopeBulk, Handler: "orders.archive"},
		},
	}
}

func TestActionSchemaValidation(t *testing.T) {
	if err := actionSchema().Validate(); err != nil {
		t.Fatalf("valid schema: %v", err)
	}
	cases := map[string]func(*Schema){
		"duplicate action":  func(s *Schema) { s.Actions = append(s.Actions, s.Actions[0]) },
		"no target":         func(s *Schema) { s.Actions[0].Workflow = "" },
		"two targets":       func(s *Schema) { s.Actions[0].Handler = "orders.notify" },
		"bad scope":         func(s *Schema) { s.Actions[0].Scope = "screen" },
		"bad permission":    func(s *Schema) { s.Actions[0].Permission = "Notify" },
		"unknown condition": func(s *Schema) { s.Actions[0].When = "missing == 1" },
		"duplicate input": func(s *Schema) {
			s.Actions[0].Inputs = append(s.Actions[0].Inputs, s.Actions[0].Inputs[0])
		},
		"select without options": func(s *Schema) { s.Actions[0].Inputs[1].Options = nil },
		"text with options":      func(s *Schema) { s.Actions[0].Inputs[0].Options = []string{"a"} },
		"number with max length": func(s *Schema) {
			s.Actions[0].Inputs[1] = ActionInput{ID: "count", Label: "Count", Kind: ActionInputNumber, MaxLength: 3}
		},
		"backwards bounds": func(s *Schema) {
			low, high := 10.0, 1.0
			s.Actions[0].Inputs[1] = ActionInput{ID: "count", Label: "Count", Kind: ActionInputNumber, Min: &low, Max: &high}
		},
		"transition duplicate input": func(s *Schema) {
			s.States.Transitions[0].Inputs = append(s.States.Transitions[0].Inputs, s.States.Transitions[0].Inputs[0])
		},
		"transition bad input kind": func(s *Schema) {
			s.States.Transitions[0].Inputs[0].Kind = "object"
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			schema := actionSchema()
			mutate(&schema)
			if err := schema.Validate(); err == nil {
				t.Fatal("invalid schema was accepted")
			}
		})
	}
}

func TestActionInputsAreValidated(t *testing.T) {
	action, ok := actionSchema().ActionByID("notify")
	if !ok {
		t.Fatal("action missing")
	}
	clean, err := action.ValidateInputs(map[string]any{"message": "hi", "priority": "high"})
	if err != nil || clean["message"] != "hi" || clean["priority"] != "high" {
		t.Fatalf("valid inputs: %v %v", clean, err)
	}
	if _, err := action.ValidateInputs(map[string]any{"message": "hi", "priority": "urgent"}); !errors.Is(err, ErrActionInputInvalid) {
		t.Fatalf("enum: %v", err)
	}
	if _, err := action.ValidateInputs(map[string]any{"priority": "low"}); !errors.Is(err, ErrActionInputInvalid) {
		t.Fatalf("required: %v", err)
	}
	if _, err := action.ValidateInputs(map[string]any{"message": "hi", "surprise": true}); !errors.Is(err, ErrActionInputInvalid) {
		t.Fatalf("unknown input: %v", err)
	}
	if _, err := action.ValidateInputs(map[string]any{"message": "too long here"}); !errors.Is(err, ErrActionInputInvalid) {
		t.Fatalf("max length: %v", err)
	}
	if _, err := action.ValidateInputs(map[string]any{"message": "hi", "priority": nil}); err != nil {
		t.Fatalf("null optional input must be ignored: %v", err)
	}
	if _, err := action.ValidateInputs(map[string]any{"message": "   "}); !errors.Is(err, ErrActionInputInvalid) {
		t.Fatalf("blank required text: %v", err)
	}
}

func TestActionConditionFailsClosed(t *testing.T) {
	action, _ := actionSchema().ActionByID("notify")
	if ok, err := action.ActionHolds(map[string]any{"status": "draft"}); err != nil || !ok {
		t.Fatalf("matching condition: %v %v", ok, err)
	}
	if _, err := action.ActionHolds(map[string]any{"status": "approved"}); !errors.Is(err, ErrActionForbidden) {
		t.Fatalf("non-matching condition: %v", err)
	}
}

func TestTransitionInputsAreValidated(t *testing.T) {
	schema := actionSchema()
	repo := newMemoryHookRepo(schema)
	service := Service{Repository: repo}
	ctx := context.Background()
	record, err := service.CreateRecord(ctx, "orders", map[string]any{"note": "hello"})
	if err != nil {
		t.Fatal(err)
	}
	can := func(permission string) bool { return permission == "order.approve" }

	if _, err := service.Transition(ctx, "orders", record.ID, "approved", record.Version, can); !errors.Is(err, ErrTransitionInputInvalid) {
		t.Fatalf("missing required input: %v", err)
	}
	if _, err := service.TransitionWithInputs(ctx, "orders", record.ID, "approved", record.Version, map[string]any{"comment": "ok", "extra": true}, can); !errors.Is(err, ErrTransitionInputInvalid) {
		t.Fatalf("unknown input: %v", err)
	}
	moved, err := service.TransitionWithInputs(ctx, "orders", record.ID, "approved", record.Version, map[string]any{"comment": "looks good"}, can)
	if err != nil {
		t.Fatalf("valid inputs: %v", err)
	}
	if moved.Data["status"] != "approved" {
		t.Fatalf("status = %v", moved.Data["status"])
	}
	// The next step needs a select input, so an empty object is refused and a
	// valid one moves the record.
	if _, err := service.Transition(ctx, "orders", record.ID, "void", moved.Version, can); !errors.Is(err, ErrTransitionInputInvalid) {
		t.Fatalf("missing select input: %v", err)
	}
	final, err := service.TransitionWithInputs(ctx, "orders", record.ID, "void", moved.Version, map[string]any{"reason": "duplicate"}, can)
	if err != nil || final.Data["status"] != "void" {
		t.Fatalf("void: %v %v", final.Data, err)
	}
}
