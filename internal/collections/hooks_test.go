package collections

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"
)

type memoryHookRepo struct {
	schemas map[string]Schema
	records map[string]map[string]Record
}

func newMemoryHookRepo(schemas ...Schema) *memoryHookRepo {
	r := &memoryHookRepo{
		schemas: make(map[string]Schema),
		records: make(map[string]map[string]Record),
	}
	for _, s := range schemas {
		r.schemas[s.ID] = s
		r.records[s.ID] = make(map[string]Record)
	}
	return r
}

func (r *memoryHookRepo) ListSchemas(context.Context) ([]Schema, error) {
	out := make([]Schema, 0, len(r.schemas))
	for _, s := range r.schemas {
		out = append(out, s)
	}
	return out, nil
}
func (r *memoryHookRepo) GetSchema(_ context.Context, id string) (Schema, error) {
	s, ok := r.schemas[id]
	if !ok {
		return Schema{}, ErrCollectionNotFound
	}
	return s, nil
}
func (r *memoryHookRepo) CreateSchema(_ context.Context, s Schema) error {
	r.schemas[s.ID] = s
	r.records[s.ID] = make(map[string]Record)
	return nil
}
func (r *memoryHookRepo) UpdateSchema(_ context.Context, s Schema) error {
	r.schemas[s.ID] = s
	return nil
}
func (r *memoryHookRepo) DeleteSchema(_ context.Context, id string) error {
	delete(r.schemas, id)
	delete(r.records, id)
	return nil
}
func (r *memoryHookRepo) QueryRecords(_ context.Context, col string, _ Query) ([]Record, error) {
	var out []Record
	for _, rec := range r.records[col] {
		out = append(out, rec)
	}
	return out, nil
}
func (r *memoryHookRepo) AggregateRecords(context.Context, string, AggregateQuery) ([]map[string]any, error) {
	return nil, nil
}
func (r *memoryHookRepo) CountMatches(context.Context, string, Query, []MatchCountGroup) ([]int, error) {
	return nil, nil
}
func (r *memoryHookRepo) GetRecord(_ context.Context, col, id string) (Record, error) {
	rec, ok := r.records[col][id]
	if !ok {
		return Record{}, ErrRecordNotFound
	}
	return rec, nil
}
func (r *memoryHookRepo) SaveRecord(_ context.Context, col, id string, data map[string]any, _ []Field, _ int) (Record, error) {
	now := time.Now().UTC()
	if id == "" {
		id = "rec_1"
		rec := Record{ID: id, CollectionID: col, Data: maps.Clone(data), Version: 1, CreatedAt: now, UpdatedAt: now}
		r.records[col][id] = rec
		return rec, nil
	}
	prev, ok := r.records[col][id]
	if !ok {
		return Record{}, ErrRecordNotFound
	}
	rec := Record{ID: id, CollectionID: col, Data: maps.Clone(data), Version: prev.Version + 1, CreatedAt: prev.CreatedAt, UpdatedAt: now}
	r.records[col][id] = rec
	return rec, nil
}
func (r *memoryHookRepo) DeleteRecord(_ context.Context, col, id string) error {
	if _, ok := r.records[col][id]; !ok {
		return ErrRecordNotFound
	}
	delete(r.records[col], id)
	return nil
}
func (r *memoryHookRepo) RecordExists(_ context.Context, col, id string) (bool, error) {
	_, ok := r.records[col][id]
	return ok, nil
}

func TestRecordHooksLifecycle(t *testing.T) {
	schema := Schema{
		ID:    "orders",
		Label: "Orders",
		Fields: []Field{
			{ID: "code", Label: "Code", Kind: Text, Required: true},
			{ID: "note", Label: "Note", Kind: Text},
		},
	}
	repo := newMemoryHookRepo(schema)
	var trace []string
	rejectErr := errors.New("blocked by hook")

	svc := Service{
		Repository: repo,
		Hooks: &RecordHooks{
			BeforeCreate: func(_ context.Context, col string, data map[string]any) error {
				trace = append(trace, "before_create:"+col)
				if data["code"] == "BAD" {
					return rejectErr
				}
				data["note"] = "enriched"
				return nil
			},
			AfterCreate: func(_ context.Context, rec Record) {
				trace = append(trace, "after_create:"+rec.ID)
			},
			BeforeUpdate: func(_ context.Context, col, id string, data map[string]any, stored *Record) error {
				trace = append(trace, "before_update:"+stored.Data["code"].(string))
				if data["note"] == "forbidden" {
					return rejectErr
				}
				return nil
			},
			AfterUpdate: func(_ context.Context, rec Record) {
				trace = append(trace, "after_update:"+rec.ID)
			},
			BeforeDelete: func(_ context.Context, col, id string, stored *Record) error {
				trace = append(trace, "before_delete:"+stored.Data["code"].(string))
				if stored.Data["code"] == "LOCKED" {
					return rejectErr
				}
				return nil
			},
			AfterDelete: func(_ context.Context, col, id string, stored *Record) {
				trace = append(trace, "after_delete:"+id+":"+stored.Data["code"].(string))
			},
		},
	}

	ctx := context.Background()
	if _, err := svc.CreateRecord(ctx, "orders", map[string]any{"code": "BAD"}); !errors.Is(err, rejectErr) {
		t.Fatalf("expected rejectErr, got %v", err)
	}

	created, err := svc.CreateRecord(ctx, "orders", map[string]any{"code": "ORD-1"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Data["note"] != "enriched" {
		t.Fatalf("expected enriched note, got %v", created.Data)
	}

	if _, err := svc.UpdateRecord(ctx, "orders", created.ID, map[string]any{"code": "ORD-1", "note": "forbidden"}); !errors.Is(err, rejectErr) {
		t.Fatalf("expected update rejectErr, got %v", err)
	}

	updated, err := svc.UpdateRecord(ctx, "orders", created.ID, map[string]any{"code": "ORD-1", "note": "ok"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 {
		t.Fatalf("version = %d, want 2", updated.Version)
	}

	if err := svc.DeleteRecord(ctx, "orders", created.ID); err != nil {
		t.Fatal(err)
	}
	if len(trace) != 8 {
		t.Fatalf("unexpected trace (%d): %v", len(trace), trace)
	}
}
