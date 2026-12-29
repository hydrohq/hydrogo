package collections

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func TestNormalizeAndCompileAccessRuleToSQL(t *testing.T) {
	norm := NormalizeRule(`@request.auth.id == record.owner_id && @auth.isMember == true`)
	if strings.Contains(norm, "@request") || strings.Contains(norm, "record.") {
		t.Fatalf("unexpected normalized rule: %q", norm)
	}

	makeParam := func() (SQLParamFunc, *[]any) {
		var args []any
		return func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}, &args
	}
	extract := func(f string) string { return "json_extract(data, '$." + f + "')" }

	adminAuth := AuthContext{ID: "u-admin", Email: "admin@example.test", Role: "admin", IsAdmin: true}
	memberAuth := AuthContext{ID: "u-mem", Email: "mem@example.test", Role: "member", IsMember: true}

	// Static shorthands
	for _, tc := range []struct {
		rule string
		auth AuthContext
		want string
	}{
		{"", memberAuth, "1=1"},
		{"public", AuthContext{}, "1=1"},
		{"true", AuthContext{}, "1=1"},
		{"false", adminAuth, "1=0"},
		{"admin", adminAuth, "1=1"},
		{"admin", memberAuth, "1=0"},
		{"member", memberAuth, "1=1"},
		{"member", AuthContext{}, "1=0"},
	} {
		param, _ := makeParam()
		got, err := CompileAccessRuleToSQL(database.Postgres, tc.rule, tc.auth, param, extract)
		if err != nil || got != tc.want {
			t.Fatalf("rule=%q got=%q err=%v want=%q", tc.rule, got, err, tc.want)
		}
	}

	// Rich expression across Postgres and SQLite dialects
	for _, dialect := range []database.Dialect{database.Postgres, database.SQLite} {
		param, args := makeParam()
		got, err := CompileAccessRuleToSQL(dialect, `owner_id == @request.auth.id && status != 'archived' && !empty(title) || @auth.isAdmin == true`, memberAuth, param, extract)
		if err != nil {
			t.Fatalf("dialect=%s err=%v", dialect, err)
		}
		if !strings.Contains(got, "AND") || !strings.Contains(got, "OR") || !strings.Contains(got, "IS NULL") {
			t.Fatalf("dialect=%s unexpected SQL: %s", dialect, got)
		}
		if len(*args) == 0 || (*args)[0] != "u-mem" {
			t.Fatalf("dialect=%s expected bound auth id, got args=%v", dialect, *args)
		}
	}

	// Auth fields, comparisons, bool literals, nil expr
	param, args := makeParam()
	got, err := CompileAccessRuleToSQL(database.SQLite, `email == @request.auth.email && role == @request.auth.role && active == true && score >= 10 && score < 100 && rank <= 5 && total > -1 && @auth.isMember == false`, memberAuth, param, extract)
	if err != nil || len(*args) < 4 || !strings.Contains(got, ">=") {
		t.Fatalf("rich compile got=%q args=%v err=%v", got, *args, err)
	}
	var nilExpr *Expr
	if s, err := nilExpr.CompileToSQL(database.SQLite, memberAuth, param, extract); err != nil || s != "1=1" {
		t.Fatalf("nil Expr got=%q err=%v", s, err)
	}

	// Unsupported function call must fail closed
	param, _ = makeParam()
	if _, err := CompileAccessRuleToSQL(database.Postgres, `abs(score) == 5`, memberAuth, param, extract); !errors.Is(err, ErrInvalidExpression) {
		t.Fatalf("expected ErrInvalidExpression for unsupported SQL pushdown function, got %v", err)
	}
	if _, err := CompileAccessRuleToSQL(database.Postgres, `evil_fn(title) == 'x'`, memberAuth, param, extract); !errors.Is(err, ErrInvalidExpression) {
		t.Fatalf("expected ErrInvalidExpression for unknown function, got %v", err)
	}
	// Unsupported arithmetic operator in access rule fails closed
	if _, err := CompileAccessRuleToSQL(database.Postgres, `score + 1 == 2`, memberAuth, param, extract); !errors.Is(err, ErrInvalidExpression) {
		t.Fatalf("expected ErrInvalidExpression for unsupported op, got %v", err)
	}
	// Invalid expression syntax must fail closed
	if _, err := CompileAccessRuleToSQL(database.Postgres, `owner_id ===`, memberAuth, param, extract); err == nil {
		t.Fatal("expected parse error for invalid expression")
	}
}

func TestNextCursorAndRevisionActor(t *testing.T) {
	ts := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	rec := Record{ID: "rec_01", CreatedAt: ts.Add(-time.Hour), UpdatedAt: ts}

	// Default updated_at cursor round-trip
	cur := NextCursor(Query{}, rec)
	if cur == "" {
		t.Fatal("expected non-empty cursor for default sort")
	}
	decoded, err := DecodeCursor(cur)
	if err != nil || decoded.Field != SortUpdatedAt || !decoded.Desc || decoded.ID != "rec_01" {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}
	if err := validateCursor(&decoded, Query{}); err != nil {
		t.Fatalf("validateCursor: %v", err)
	}

	// created_at ascending cursor
	qCreated := Query{Sort: &Sort{Field: SortCreatedAt, Desc: false}}
	cur2 := NextCursor(qCreated, rec)
	d2, err := DecodeCursor(cur2)
	if err != nil || d2.Field != SortCreatedAt || d2.Desc {
		t.Fatalf("created_at cursor=%+v err=%v", d2, err)
	}

	// Field sort cannot use cursor
	if NextCursor(Query{Sort: &Sort{Field: "title", Kind: "string"}}, rec) != "" {
		t.Fatal("expected empty cursor for field sort")
	}
	if _, err := DecodeCursor("not-valid!!!"); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("expected ErrInvalidQuery, got %v", err)
	}
	if err := validateCursor(&decoded, Query{Offset: 10}); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("expected ErrInvalidQuery with offset, got %v", err)
	}

	// Revision actor trimming & context helper
	ctx := WithActor(context.Background(), "  admin@example.test  ")
	if got := ActorFromContext(ctx); got != "admin@example.test" {
		t.Fatalf("ActorFromContext=%q", got)
	}
	longActor := strings.Repeat("a", 400)
	if got := ActorFromContext(WithActor(context.Background(), longActor)); len(got) != 320 {
		t.Fatalf("expected actor clamped to 320 bytes, got %d", len(got))
	}
	if got := ActorFromContext(context.Background()); got != "" {
		t.Fatalf("expected empty actor, got %q", got)
	}
}

func TestEvalConditionCalendarSlotsAndErrors(t *testing.T) {
	ok, err := EvalCondition(`status == 'approved' && total >= 100`, map[string]any{"status": "approved", "total": 150.5})
	if err != nil || !ok {
		t.Fatalf("EvalCondition ok=%v err=%v", ok, err)
	}
	ok, err = EvalCondition(`status == 'approved'`, map[string]any{"status": "draft"})
	if err != nil || ok {
		t.Fatalf("EvalCondition false case ok=%v err=%v", ok, err)
	}

	// Error wrappers
	convErr := &AlreadyConvertedError{TargetCollection: "invoices", TargetID: "inv_1"}
	if convErr.Error() == "" || !errors.Is(convErr, ErrAlreadyConverted) {
		t.Fatalf("AlreadyConvertedError unwrap failed: %v", convErr)
	}
	winErr := &CalendarWindowError{Field: "ends_at", Message: "must be after starts_at"}
	if !strings.Contains(winErr.Error(), "ends_at") || !errors.Is(winErr, ErrCalendarWindow) {
		t.Fatalf("CalendarWindowError=%q unwrap=%v", winErr.Error(), errors.Unwrap(winErr))
	}
	confErr := &CalendarConflictError{RecordID: "evt_1"}
	if !strings.Contains(confErr.Error(), "evt_1") || !errors.Is(confErr, ErrCalendarConflict) {
		t.Fatalf("CalendarConflictError=%q unwrap=%v", confErr.Error(), errors.Unwrap(confErr))
	}

	// Calendar parsing & slot validation
	if _, ok := calendarParse(""); ok {
		t.Fatal("empty date should not parse")
	}
	if _, ok := calendarParse("not-a-date"); ok {
		t.Fatal("invalid date should not parse")
	}
	for _, sample := range []string{"2026-12-29T10:00:00Z", "2026-12-29T10:00:00", "2026-12-29T10:00", "2026-12-29"} {
		if _, ok := calendarParse(sample); !ok {
			t.Fatalf("expected %q to parse", sample)
		}
	}

	g := CalendarGuard{StartsAt: "starts_at", EndsAt: "ends_at", ResourceField: "room"}
	start, end, res, err := g.slot(map[string]any{
		"starts_at": "2026-12-29T10:00:00Z",
		"ends_at":   "2026-12-29T11:00:00Z",
		"room":      "boardroom",
	})
	if err != nil || !start.Before(end) || res != "boardroom" {
		t.Fatalf("slot got start=%v end=%v res=%q err=%v", start, end, res, err)
	}
	if _, _, _, err := g.slot(map[string]any{"starts_at": "2026-12-29T12:00:00Z", "ends_at": "2026-12-29T11:00:00Z"}); err == nil {
		t.Fatal("expected error for reversed calendar slot")
	}
	if _, _, _, err := g.slot(map[string]any{"starts_at": "bad", "ends_at": "2026-12-29T11:00:00Z"}); err == nil {
		t.Fatal("expected error for invalid calendar start")
	}
	if _, _, _, err := g.slot(map[string]any{"ends_at": "2026-12-29T11:00:00Z"}); err == nil {
		t.Fatal("expected error for missing calendar start")
	}
	ctx := tenant.WithScope(context.Background(), tenant.Scope{TenantID: "t1", Slug: "t1"})
	if key := g.lockKey(ctx, "bookings", "room-a"); !strings.Contains(key, "t1") || !strings.Contains(key, "room-a") {
		t.Fatalf("unexpected lockKey: %q", key)
	}
	if got := calendarText(map[string]any{"room": "a"}, "room"); got != "a" {
		t.Fatalf("calendarText=%q", got)
	}
	if got := calendarText(map[string]any{"room": "a"}, ""); got != "" {
		t.Fatalf("calendarText empty field=%q", got)
	}
}

func TestRollupValidateCarryFormatsAndCalendarStoredWindow(t *testing.T) {
	// calendarStoredWindow accepts RFC3339Nano, RFC3339, local datetime and rejects missing/bad bounds
	guard := &CalendarGuard{StartsAt: "starts_at", EndsAt: "ends_at"}
	start, end, ok := calendarStoredWindow(map[string]any{
		"starts_at": "2026-12-29T10:00:00.123456Z",
		"ends_at":   "2026-12-29T11:30",
	}, guard)
	if !ok || !start.Before(end) {
		t.Fatalf("calendarStoredWindow ok=%v start=%v end=%v", ok, start, end)
	}
	if _, _, ok := calendarStoredWindow(map[string]any{"starts_at": " ", "ends_at": "bad"}, guard); ok {
		t.Fatal("expected invalid stored window to return ok=false")
	}

	// Rollup validate + carryRollups
	if err := (&Rollup{From: "items", Via: "order_id", Sum: "amount"}).validate(); err != nil {
		t.Fatalf("valid rollup rejected: %v", err)
	}
	if err := (&Rollup{From: "bad id!", Via: "order_id"}).validate(); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("expected ErrInvalidSchema, got %v", err)
	}
	schema := Schema{
		Fields: []Field{
			{ID: "total", Kind: Number, Rollup: &Rollup{From: "items", Via: "order_id", Sum: "amount"}},
		},
	}
	cleanNew := map[string]any{}
	if err := schema.carryRollups(cleanNew, nil); err != nil || cleanNew["total"] != 0.0 {
		t.Fatalf("carryRollups new clean=%v err=%v", cleanNew, err)
	}
	cleanUpd := map[string]any{}
	if err := schema.carryRollups(cleanUpd, &Record{Data: map[string]any{"total": 42.5}}); err != nil || cleanUpd["total"] != 42.5 {
		t.Fatalf("carryRollups update clean=%v err=%v", cleanUpd, err)
	}

	// validateLineCellFormat matrix
	for _, tc := range []struct {
		name string
		cell Field
		want bool
	}{
		{"plain", Field{Kind: Text}, true},
		{"orphan currency", Field{Kind: Number, Currency: "USD"}, false},
		{"currency_field rejected", Field{Kind: Number, Format: FormatCurrency, CurrencyField: "cur"}, false},
		{"email ok", Field{Kind: Text, Format: FormatEmail}, true},
		{"email wrong kind", Field{Kind: Number, Format: FormatEmail}, false},
		{"phone ok", Field{Kind: Text, Format: FormatPhone}, true},
		{"url ok", Field{Kind: Text, Format: FormatURL}, true},
		{"currency ok", Field{Kind: Number, Format: FormatCurrency, Currency: "USD"}, true},
		{"currency bad code", Field{Kind: Number, Format: FormatCurrency, Currency: "usd1"}, false},
		{"percent ok", Field{Kind: Number, Format: FormatPercent}, true},
		{"rating wrong kind", Field{Kind: Text, Format: FormatRating}, false},
		{"unknown format", Field{Kind: Text, Format: "unknown"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateLineCellFormat(tc.cell)
			if (err == nil) != tc.want {
				t.Fatalf("validateLineCellFormat(%+v) err=%v wantOK=%v", tc.cell, err, tc.want)
			}
		})
	}

	// Service revisions fail closed when Repository is nil
	var svc Service
	if _, err := svc.ListRevisions(context.Background(), "col", "rec", 10); !errors.Is(err, ErrCollectionNotFound) {
		t.Fatalf("expected ErrCollectionNotFound, got %v", err)
	}
	if _, err := svc.GetRevision(context.Background(), "col", "rec", 1); !errors.Is(err, ErrCollectionNotFound) {
		t.Fatalf("expected ErrCollectionNotFound, got %v", err)
	}

	// EffectiveGroupBy legacy vs spec & RecordInUseError formatting
	if got := (AggregateQuery{}).EffectiveGroupBy(); got != nil {
		t.Fatalf("expected nil group by, got %+v", got)
	}
	legacy := (AggregateQuery{GroupBy: []string{"status", "owner"}}).EffectiveGroupBy()
	if len(legacy) != 2 || legacy[0].Field != "status" || legacy[0].Alias != "status" {
		t.Fatalf("unexpected legacy EffectiveGroupBy: %+v", legacy)
	}
	specs := (AggregateQuery{GroupBySpecs: []GroupBySpec{{Field: "created_at", Alias: "month"}}}).EffectiveGroupBy()
	if len(specs) != 1 || specs[0].Alias != "month" {
		t.Fatalf("unexpected specs EffectiveGroupBy: %+v", specs)
	}
	inUse := &RecordInUseError{CollectionID: "accounts", RecordID: "a1", ReferencingCollection: "orders", ReferencingRecordID: "o1", FieldID: "account_id"}
	if !strings.Contains(inUse.Error(), "accounts") || !errors.Is(inUse, ErrRecordInUse) {
		t.Fatalf("RecordInUseError=%q unwrap=%v", inUse.Error(), errors.Unwrap(inUse))
	}

	// validateLineCell guards
	badDec := 99
	minV, maxV := 10.0, 5.0
	for _, tc := range []struct {
		name string
		cell Field
		want bool
	}{
		{"valid text", Field{ID: "note", Label: "Note", Kind: Text}, true},
		{"bad kind", Field{ID: "nested", Label: "Nested", Kind: Lines}, false},
		{"bad id", Field{ID: "Bad!", Label: "Bad", Kind: Text}, false},
		{"missing label", Field{ID: "note", Label: "", Kind: Text}, false},
		{"unique rejected", Field{ID: "sku", Label: "SKU", Kind: Text, Unique: true}, false},
		{"relation rejected", Field{ID: "rel", Label: "Rel", Kind: Text, Relation: "orders"}, false},
		{"decimals out of range", Field{ID: "qty", Label: "Qty", Kind: Number, Decimals: &badDec}, false},
		{"min > max", Field{ID: "qty", Label: "Qty", Kind: Number, Min: &minV, Max: &maxV}, false},
		{"select valid", Field{ID: "st", Label: "Status", Kind: Select, Options: []string{"open", "closed"}}, true},
		{"select empty", Field{ID: "st", Label: "Status", Kind: Select}, false},
		{"select blank option", Field{ID: "st", Label: "Status", Kind: Select, Options: []string{"  "}}, false},
		{"select dup", Field{ID: "st", Label: "Status", Kind: Select, Options: []string{"a", "a"}}, false},
		{"options on text", Field{ID: "note", Label: "Note", Kind: Text, Options: []string{"a"}}, false},
		{"select overlong option", Field{ID: "st", Label: "Status", Kind: Select, Options: []string{strings.Repeat("x", 300)}}, false},
		{"bad format propagated", Field{ID: "badfmt", Label: "Bad", Kind: Number, Format: "bad"}, false},
	} {
		t.Run("linecell/"+tc.name, func(t *testing.T) {
			err := validateLineCell(tc.cell)
			if (err == nil) != tc.want {
				t.Fatalf("validateLineCell(%+v) err=%v wantOK=%v", tc.cell, err, tc.want)
			}
		})
	}

	// ParseAggregateQuery & calendarLocks
	if _, ok, err := ParseAggregateQuery(url.Values{}); err != nil || ok {
		t.Fatalf("empty aggregate query ok=%v err=%v", ok, err)
	}
	if _, ok, err := ParseAggregateQuery(url.Values{"aggregate": {"sum:amount"}, "group_by": {"status"}}); err != nil || !ok {
		t.Fatalf("valid aggregate query ok=%v err=%v", ok, err)
	}
	if _, _, err := ParseAggregateQuery(url.Values{"aggregate": {"evil(amount)"}}); err == nil {
		t.Fatal("expected error for invalid aggregate function")
	}
	if got := (&Service{}).calendarLocks(); got == nil {
		t.Fatal("expected default calendarLocks registry")
	}
}
