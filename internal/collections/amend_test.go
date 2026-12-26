package collections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"
)

type amendTestRepo struct {
	mu      sync.Mutex
	schemas map[string]Schema
	records map[string]map[string]Record
	seq     int
}

func newAmendTestRepo(schemas ...Schema) *amendTestRepo {
	r := &amendTestRepo{
		schemas: make(map[string]Schema),
		records: make(map[string]map[string]Record),
	}
	for _, s := range schemas {
		r.schemas[s.ID] = s
		r.records[s.ID] = make(map[string]Record)
	}
	return r
}

func (r *amendTestRepo) InTransaction(_ context.Context, fn func(Repository) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Snapshot records for rollback on error.
	snapshot := make(map[string]map[string]Record, len(r.records))
	for col, recs := range r.records {
		cp := make(map[string]Record, len(recs))
		for id, rec := range recs {
			recCopy := rec
			recCopy.Data = maps.Clone(rec.Data)
			cp[id] = recCopy
		}
		snapshot[col] = cp
	}
	tx := &amendTxRepo{parent: r}
	if err := fn(tx); err != nil {
		r.records = snapshot
		return err
	}
	return nil
}

type amendTxRepo struct {
	parent *amendTestRepo
}

func (r *amendTestRepo) ListSchemas(context.Context) ([]Schema, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Schema, 0, len(r.schemas))
	for _, s := range r.schemas {
		out = append(out, s)
	}
	return out, nil
}
func (r *amendTxRepo) ListSchemas(context.Context) ([]Schema, error) {
	out := make([]Schema, 0, len(r.parent.schemas))
	for _, s := range r.parent.schemas {
		out = append(out, s)
	}
	return out, nil
}
func (r *amendTestRepo) GetSchema(_ context.Context, id string) (Schema, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.schemas[id]
	if !ok {
		return Schema{}, ErrCollectionNotFound
	}
	return s, nil
}
func (r *amendTxRepo) GetSchema(_ context.Context, id string) (Schema, error) {
	s, ok := r.parent.schemas[id]
	if !ok {
		return Schema{}, ErrCollectionNotFound
	}
	return s, nil
}
func (r *amendTestRepo) CreateSchema(context.Context, Schema) error { return nil }
func (r *amendTxRepo) CreateSchema(context.Context, Schema) error   { return nil }
func (r *amendTestRepo) UpdateSchema(context.Context, Schema) error { return nil }
func (r *amendTxRepo) UpdateSchema(context.Context, Schema) error   { return nil }
func (r *amendTestRepo) DeleteSchema(context.Context, string) error { return nil }
func (r *amendTxRepo) DeleteSchema(context.Context, string) error   { return nil }

func (r *amendTestRepo) QueryRecords(ctx context.Context, col string, q Query) ([]Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return (&amendTxRepo{parent: r}).QueryRecords(ctx, col, q)
}
func (r *amendTxRepo) QueryRecords(_ context.Context, col string, q Query) ([]Record, error) {
	recs, ok := r.parent.records[col]
	if !ok {
		return nil, ErrCollectionNotFound
	}
	var out []Record
	for _, rec := range recs {
		if len(q.Where) > 0 && q.Where[0].Op == Equals {
			if rec.Data[q.Where[0].Field] != q.Where[0].Value {
				continue
			}
		}
		cp := rec
		cp.Data = maps.Clone(rec.Data)
		out = append(out, cp)
	}
	return out, nil
}
func (r *amendTestRepo) AggregateRecords(context.Context, string, AggregateQuery) ([]map[string]any, error) {
	return nil, nil
}
func (r *amendTxRepo) AggregateRecords(context.Context, string, AggregateQuery) ([]map[string]any, error) {
	return nil, nil
}
func (r *amendTestRepo) GetRecord(ctx context.Context, col, id string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return (&amendTxRepo{parent: r}).GetRecord(ctx, col, id)
}
func (r *amendTxRepo) GetRecord(_ context.Context, col, id string) (Record, error) {
	recs, ok := r.parent.records[col]
	if !ok {
		return Record{}, ErrCollectionNotFound
	}
	rec, ok := recs[id]
	if !ok {
		return Record{}, ErrRecordNotFound
	}
	cp := rec
	cp.Data = maps.Clone(rec.Data)
	return cp, nil
}
func (r *amendTestRepo) SaveRecord(ctx context.Context, col, id string, data map[string]any, unique []Field, expectedVersion int) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return (&amendTxRepo{parent: r}).SaveRecord(ctx, col, id, data, unique, expectedVersion)
}
func (r *amendTxRepo) SaveRecord(_ context.Context, col, id string, data map[string]any, unique []Field, expectedVersion int) (Record, error) {
	recs, ok := r.parent.records[col]
	if !ok {
		return Record{}, ErrCollectionNotFound
	}
	now := time.Now().UTC()
	var version int
	createdAt := now
	if id == "" {
		r.parent.seq++
		id = fmt.Sprintf("r_%d", r.parent.seq)
		version = 1
	} else {
		existing, exists := recs[id]
		if !exists {
			return Record{}, ErrRecordNotFound
		}
		if expectedVersion > 0 && existing.Version != expectedVersion {
			return Record{}, ErrVersionConflict
		}
		version = existing.Version + 1
		createdAt = existing.CreatedAt
	}
	for _, uf := range unique {
		val, present := data[uf.ID]
		if !present {
			continue
		}
		for otherID, other := range recs {
			if otherID == id {
				continue
			}
			if other.Data[uf.ID] == val {
				return Record{}, ErrUniqueValue
			}
		}
	}
	rec := Record{ID: id, CollectionID: col, Data: maps.Clone(data), Version: version, CreatedAt: createdAt, UpdatedAt: now}
	recs[id] = rec
	cp := rec
	cp.Data = maps.Clone(rec.Data)
	return cp, nil
}
func (r *amendTestRepo) DeleteRecord(ctx context.Context, col, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return (&amendTxRepo{parent: r}).DeleteRecord(ctx, col, id)
}
func (r *amendTxRepo) DeleteRecord(_ context.Context, col, id string) error {
	recs, ok := r.parent.records[col]
	if !ok {
		return ErrCollectionNotFound
	}
	if _, exists := recs[id]; !exists {
		return ErrRecordNotFound
	}
	delete(recs, id)
	return nil
}
func (r *amendTestRepo) CountMatches(ctx context.Context, col string, base Query, groups []MatchCountGroup) ([]int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return (&amendTxRepo{parent: r}).CountMatches(ctx, col, base, groups)
}

func (r *amendTestRepo) RecordExists(ctx context.Context, col, id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return (&amendTxRepo{parent: r}).RecordExists(ctx, col, id)
}
func (r *amendTxRepo) CountMatches(_ context.Context, _ string, _ Query, groups []MatchCountGroup) ([]int, error) {
	return make([]int, len(groups)), nil
}

func (r *amendTxRepo) RecordExists(_ context.Context, col, id string) (bool, error) {
	recs, ok := r.parent.records[col]
	if !ok {
		return false, nil
	}
	_, exists := recs[id]
	return exists, nil
}

func amendTestSchema() Schema {
	return Schema{
		ID:    "invoices",
		Label: "Invoices",
		Fields: []Field{
			{ID: "number", Label: "Number", Kind: Text, Unique: true, Required: true},
			{ID: "status", Label: "Status", Kind: Select, Options: []string{"draft", "posted", "cancelled"}},
			{ID: "amount", Label: "Amount", Kind: Number},
			{ID: "amended_from", Label: "Amended From", Kind: Relation, Relation: "invoices"},
		},
		Rules: []Rule{
			{When: "status == 'posted' || status == 'cancelled'", Immutable: true, Message: "Locked"},
		},
		States: &StateMachine{
			Field:   "status",
			Initial: "draft",
			Transitions: []Transition{
				{From: "draft", To: "posted", Permission: "invoice.post"},
				{From: "posted", To: "cancelled", Permission: "invoice.cancel"},
			},
			Amend: &AmendPolicy{
				CancelState:      "cancelled",
				AmendedFromField: "amended_from",
				NumberField:      "number",
				Permission:       "invoice.amend",
			},
		},
	}
}

func TestNextRevisionNumber(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"INV-2026-00001", "INV-2026-00001-v2"},
		{"INV-2026-00001-v2", "INV-2026-00001-v3"},
		{"INV-2026-00001-v9", "INV-2026-00001-v10"},
		{"INV-v2-001", "INV-v2-001-v2"},
	}
	for _, tc := range cases {
		if got := NextRevisionNumber(tc.in); got != tc.want {
			t.Errorf("NextRevisionNumber(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSchemaValidateAmendPolicy(t *testing.T) {
	valid := amendTestSchema()
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid schema rejected: %v", err)
	}

	badCancel := amendTestSchema()
	badCancel.States.Amend.CancelState = "draft"
	if err := badCancel.Validate(); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("cancel_state=initial accepted: %v", err)
	}

	badRelation := amendTestSchema()
	badRelation.Fields[3].Relation = "other"
	if err := badRelation.Validate(); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("non-self amended_from accepted: %v", err)
	}

	badNumber := amendTestSchema()
	badNumber.States.Amend.NumberField = "amount"
	if err := badNumber.Validate(); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("non-text number_field accepted: %v", err)
	}
}

func TestAmendWorkflowAndImmutableRule(t *testing.T) {
	ctx := context.Background()
	repo := newAmendTestRepo(amendTestSchema())
	var hookEvents []string
	svc := Service{
		Repository: repo,
		Hooks: &RecordHooks{
			AfterUpdate: func(_ context.Context, r Record) { hookEvents = append(hookEvents, "update:"+r.ID) },
			AfterCreate: func(_ context.Context, r Record) { hookEvents = append(hookEvents, "create:"+r.ID) },
		},
	}
	allow := func(string) bool { return true }

	created, err := svc.CreateRecord(ctx, "invoices", map[string]any{
		"number":       "INV-001",
		"amount":       100.0,
		"amended_from": "spoofed",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, spoofed := created.Data["amended_from"]; spoofed {
		t.Fatalf("client spoofed amended_from: %v", created.Data)
	}

	// Draft cannot be amended.
	if _, err := svc.Amend(ctx, "invoices", created.ID, 0, allow); !errors.Is(err, ErrAmendNotAllowed) {
		t.Fatalf("amend draft: got %v, want ErrAmendNotAllowed", err)
	}

	// Post the record -> becomes immutable.
	posted, err := svc.Transition(ctx, "invoices", created.ID, "posted", created.Version, allow)
	if err != nil {
		t.Fatalf("transition posted: %v", err)
	}
	if _, err := svc.UpdateRecord(ctx, "invoices", posted.ID, map[string]any{"number": "INV-001", "amount": 200.0}); !errors.Is(err, ErrRuleViolated) {
		t.Fatalf("update immutable: got %v, want ErrRuleViolated", err)
	}
	if err := svc.DeleteRecord(ctx, "invoices", posted.ID); !errors.Is(err, ErrRuleViolated) {
		t.Fatalf("delete immutable: got %v, want ErrRuleViolated", err)
	}

	// Permission check.
	if _, err := svc.Amend(ctx, "invoices", posted.ID, posted.Version, func(string) bool { return false }); !errors.Is(err, ErrTransitionForbidden) {
		t.Fatalf("amend without permission: got %v, want ErrTransitionForbidden", err)
	}

	// Stale version check.
	if _, err := svc.Amend(ctx, "invoices", posted.ID, posted.Version-1, allow); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("amend stale version: got %v, want ErrVersionConflict", err)
	}

	// Valid amend.
	res, err := svc.Amend(ctx, "invoices", posted.ID, posted.Version, allow)
	if err != nil {
		t.Fatalf("amend: %v", err)
	}
	if res.Cancelled.Data["status"] != "cancelled" || res.Cancelled.Version != posted.Version+1 {
		t.Fatalf("unexpected cancelled record: %+v", res.Cancelled)
	}
	if res.Amended.Data["status"] != "draft" || res.Amended.Data["number"] != "INV-001-v2" || res.Amended.Data["amended_from"] != posted.ID {
		t.Fatalf("unexpected amended record: %+v", res.Amended)
	}
	if len(hookEvents) != 4 {
		t.Fatalf("expected 4 hook events (create, transition update, amend cancel update, create), got %v", hookEvents)
	}

	// Double-amend is rejected.
	if _, err := svc.Amend(ctx, "invoices", posted.ID, 0, allow); !errors.Is(err, ErrAlreadyAmended) {
		t.Fatalf("second amend: got %v, want ErrAlreadyAmended", err)
	}

	// Amend v2 -> v3 chain.
	postedV2, err := svc.Transition(ctx, "invoices", res.Amended.ID, "posted", res.Amended.Version, allow)
	if err != nil {
		t.Fatalf("post v2: %v", err)
	}
	resV3, err := svc.Amend(ctx, "invoices", postedV2.ID, postedV2.Version, allow)
	if err != nil {
		t.Fatalf("amend v2: %v", err)
	}
	if resV3.Amended.Data["number"] != "INV-001-v3" || resV3.Amended.Data["amended_from"] != postedV2.ID {
		t.Fatalf("unexpected v3 record: %+v", resV3.Amended)
	}
}

func TestAmendConcurrentDoubleAmend(t *testing.T) {
	ctx := context.Background()
	repo := newAmendTestRepo(amendTestSchema())
	svc := Service{Repository: repo}
	allow := func(string) bool { return true }

	created, err := svc.CreateRecord(ctx, "invoices", map[string]any{"number": "INV-RACE-1", "amount": 50.0})
	if err != nil {
		t.Fatal(err)
	}
	posted, err := svc.Transition(ctx, "invoices", created.ID, "posted", created.Version, allow)
	if err != nil {
		t.Fatal(err)
	}

	const workers = 16
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		successes int
		conflicts int
		otherErrs []error
	)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.Amend(ctx, "invoices", posted.ID, posted.Version, allow)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrVersionConflict), errors.Is(err, ErrAlreadyAmended):
				conflicts++
			default:
				otherErrs = append(otherErrs, err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if successes != 1 || conflicts != workers-1 || len(otherErrs) != 0 {
		t.Fatalf("concurrent amend: successes=%d conflicts=%d otherErrs=%v", successes, conflicts, otherErrs)
	}
}
