package sqlstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

// advisoryStore simulates a database advisory lock shared by several processes:
// the lock is per key and held for the duration of one write, exactly like
// pg_advisory_xact_lock. Each Service below stands for one process with its own
// in-process registry, so only the advisory lock can order them.
type advisoryStore struct {
	Store
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func (s *advisoryStore) AdvisoryLock(ctx context.Context, key string) (func(), error) {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = map[string]*sync.Mutex{}
	}
	lock, ok := s.locks[key]
	if !ok {
		lock = &sync.Mutex{}
		s.locks[key] = lock
	}
	s.mu.Unlock()
	lock.Lock()
	return lock.Unlock, nil
}

func calendarBookingSchema() collections.Schema {
	return collections.Schema{ID: "slot_booking", Label: "Slot Booking", Fields: []collections.Field{
		{ID: "title", Label: "Title", Kind: collections.Text},
		{ID: "room", Label: "Room", Kind: collections.Text},
		{ID: "starts_at", Label: "Starts", Kind: collections.DateTime, Required: true},
		{ID: "ends_at", Label: "Ends", Kind: collections.DateTime, Required: true},
	}, Calendar: &collections.CalendarGuard{StartsAt: "starts_at", EndsAt: "ends_at", ResourceField: "room"}}
}

// TestCalendarGuardRejectsConflictWithoutHTTP covers the writers that never go
// through the admin API: the guard lives in the save path, so a direct service
// create is refused just like a batch or public mutation.
func TestCalendarGuardRejectsConflictWithoutHTTP(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "calendar.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	service := collections.Service{Repository: Store{DB: db, Dialect: database.SQLite}}
	if err := service.CreateSchema(ctx, calendarBookingSchema()); err != nil {
		t.Fatal(err)
	}
	first, err := service.CreateRecord(ctx, "slot_booking", map[string]any{"title": "A", "room": "r1", "starts_at": "2026-04-01T09:00:00Z", "ends_at": "2026-04-01T10:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateRecord(ctx, "slot_booking", map[string]any{"title": "B", "room": "r1", "starts_at": "2026-04-01T09:30:00Z", "ends_at": "2026-04-01T10:30:00Z"})
	var conflict *collections.CalendarConflictError
	if !errors.As(err, &conflict) || conflict.RecordID != first.ID {
		t.Fatalf("overlapping create = %v, want a conflict naming %s", err, first.ID)
	}
	if _, err := service.CreateRecord(ctx, "slot_booking", map[string]any{"title": "C", "room": "r2", "starts_at": "2026-04-01T09:30:00Z", "ends_at": "2026-04-01T10:30:00Z"}); err != nil {
		t.Fatalf("other resource: %v", err)
	}

	// An update without a version is refused before it can overwrite a slot.
	if _, err := service.UpdateRecord(ctx, "slot_booking", first.ID, map[string]any{"title": "A2", "room": "r1", "starts_at": "2026-04-01T09:00:00Z", "ends_at": "2026-04-01T10:00:00Z"}); !errors.Is(err, collections.ErrCalendarVersionRequired) {
		t.Fatalf("versionless update = %v, want ErrCalendarVersionRequired", err)
	}
}

// TestCalendarGuardSerializesTwoProcesses stands in for two servers behind a
// load balancer: each Service has its own in-process registry, so only the
// database advisory lock keeps one slot single booked.
func TestCalendarGuardSerializesTwoProcesses(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(context.Background(), database.SQLite, filepath.Join(t.TempDir(), "calendar.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(context.Background(), db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	shared := &advisoryStore{Store: Store{DB: db, Dialect: database.SQLite}}
	serviceA := collections.Service{Repository: shared, CalendarLocksRegistry: collections.NewKeyedMutex()}
	serviceB := collections.Service{Repository: shared, CalendarLocksRegistry: collections.NewKeyedMutex()}
	if err := serviceA.CreateSchema(ctx, calendarBookingSchema()); err != nil {
		t.Fatal(err)
	}

	const writers = 10
	codes := make(chan error, writers)
	var start sync.WaitGroup
	start.Add(1)
	var done sync.WaitGroup
	for index := 0; index < writers; index++ {
		service := serviceA
		if index%2 == 1 {
			service = serviceB
		}
		done.Add(1)
		go func(index int) {
			defer done.Done()
			start.Wait()
			_, err := service.CreateRecord(ctx, "slot_booking", map[string]any{"title": "T", "room": "r1", "starts_at": "2026-04-02T09:00:00Z", "ends_at": "2026-04-02T10:00:00Z"})
			codes <- err
		}(index)
	}
	start.Done()
	done.Wait()
	close(codes)
	created, conflicts := 0, 0
	for err := range codes {
		switch {
		case err == nil:
			created++
		case errors.Is(err, collections.ErrCalendarConflict):
			conflicts++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if created != 1 || conflicts != writers-1 {
		t.Fatalf("created=%d conflicts=%d", created, conflicts)
	}
}

// TestCalendarGuardRejectsConflictAcrossTimezoneOffsets covers stored datetime
// normalization: an offset timestamp and a UTC timestamp that overlap in real
// time must collide even though their textual forms differ.
func TestCalendarGuardRejectsConflictAcrossTimezoneOffsets(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "calendar-tz.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	service := collections.Service{Repository: Store{DB: db, Dialect: database.SQLite}}
	if err := service.CreateSchema(ctx, calendarBookingSchema()); err != nil {
		t.Fatal(err)
	}
	first, err := service.CreateRecord(ctx, "slot_booking", map[string]any{
		"title": "Offset booking", "room": "r1",
		"starts_at": "2026-12-20T10:00:00+03:00", "ends_at": "2026-12-20T11:00:00+03:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := first.Data["starts_at"]; got != "2026-12-20T07:00:00Z" {
		t.Fatalf("stored starts_at = %v, want UTC 2026-12-20T07:00:00Z", got)
	}
	_, err = service.CreateRecord(ctx, "slot_booking", map[string]any{
		"title": "UTC booking", "room": "r1",
		"starts_at": "2026-12-20T07:30:00Z", "ends_at": "2026-12-20T08:30:00Z",
	})
	var conflict *collections.CalendarConflictError
	if !errors.As(err, &conflict) || conflict.RecordID != first.ID {
		t.Fatalf("overlapping UTC booking = %v, want conflict naming %s", err, first.ID)
	}
	// A non-overlapping UTC slot still books cleanly.
	if _, err := service.CreateRecord(ctx, "slot_booking", map[string]any{
		"title": "Later booking", "room": "r1",
		"starts_at": "2026-12-20T08:30:00Z", "ends_at": "2026-12-20T09:30:00Z",
	}); err != nil {
		t.Fatalf("non-overlapping booking: %v", err)
	}
}

// TestCalendarGuardRejectsConflictWithLegacyOffsetRow covers upgrades: rows
// written before datetime normalization may still hold an offset string in
// data_json. The widened SQL pre-filter and the Go-side parsed overlap check
// must still catch a UTC booking that overlaps it in real time.
func TestCalendarGuardRejectsConflictWithLegacyOffsetRow(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "calendar-legacy.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	service := collections.Service{Repository: Store{DB: db, Dialect: database.SQLite}}
	if err := service.CreateSchema(ctx, calendarBookingSchema()); err != nil {
		t.Fatal(err)
	}
	legacy, err := service.CreateRecord(ctx, "slot_booking", map[string]any{
		"title": "Legacy booking", "room": "r1",
		"starts_at": "2026-12-20T10:00:00+03:00", "ends_at": "2026-12-20T11:00:00+03:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a row stored before the normalization migration: raw +03:00 text.
	legacyRaw, err := json.Marshal(map[string]any{
		"title": "Legacy booking", "room": "r1",
		"starts_at": "2026-12-20T10:00:00+03:00", "ends_at": "2026-12-20T11:00:00+03:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE hydro_collection_records SET data_json = ? WHERE id = ?`, string(legacyRaw), legacy.ID); err != nil {
		t.Fatalf("write legacy row: %v", err)
	}
	_, err = service.CreateRecord(ctx, "slot_booking", map[string]any{
		"title": "UTC booking", "room": "r1",
		"starts_at": "2026-12-20T07:30:00Z", "ends_at": "2026-12-20T08:30:00Z",
	})
	var conflict *collections.CalendarConflictError
	if !errors.As(err, &conflict) || conflict.RecordID != legacy.ID {
		t.Fatalf("overlap with legacy offset row = %v, want conflict naming %s", err, legacy.ID)
	}
}

// runCalendarGuardPagingContract books 55 non-overlapping slots around the
// widened ±24h window and leaves one legacy offset row with an old updated_at
// overlapping the requested slot. Paging must reach past the first page and
// still report the conflict on SQLite, PostgreSQL and MySQL.
func runCalendarGuardPagingContract(t *testing.T, db database.Executor, dialect database.Dialect) {
	t.Helper()
	ctx := context.Background()
	schema := calendarBookingSchema()
	schema.ID = "slot_booking_paging"
	service := collections.Service{Repository: Store{DB: db, Dialect: dialect}}
	if err := service.CreateSchema(ctx, schema); err != nil {
		t.Fatal(err)
	}
	legacy, err := service.CreateRecord(ctx, schema.ID, map[string]any{
		"title": "Legacy booking", "room": "r1",
		"starts_at": "2026-12-20T12:30:00+03:00", "ends_at": "2026-12-20T13:30:00+03:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	legacyRaw, _ := json.Marshal(map[string]any{
		"title": "Legacy booking", "room": "r1",
		"starts_at": "2026-12-20T12:30:00+03:00", "ends_at": "2026-12-20T13:30:00+03:00",
	})
	p1, p2, p3 := "?", "?", "?"
	if dialect == database.Postgres {
		p1, p2, p3 = "$1", "$2", "$3"
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf("UPDATE hydro_collection_records SET data_json = %s, updated_at = %s WHERE id = %s", p1, p2, p3), string(legacyRaw), "2020-01-01T00:00:00Z", legacy.ID); err != nil {
		t.Fatalf("write legacy row: %v", err)
	}
	base := time.Date(2026, 12, 19, 10, 30, 0, 0, time.UTC)
	for i := 0; i < 55; i++ {
		start := base.Add(time.Duration(i*25) * time.Minute)
		end := start.Add(20 * time.Minute)
		if _, err := service.CreateRecord(ctx, schema.ID, map[string]any{
			"title": fmt.Sprintf("Booking %d", i), "room": "r1",
			"starts_at": start.Format(time.RFC3339), "ends_at": end.Format(time.RFC3339),
		}); err != nil {
			t.Fatalf("nearby booking %d: %v", i, err)
		}
	}
	_, err = service.CreateRecord(ctx, schema.ID, map[string]any{
		"title": "Target booking", "room": "r1",
		"starts_at": "2026-12-20T10:00:00Z", "ends_at": "2026-12-20T11:00:00Z",
	})
	var conflict *collections.CalendarConflictError
	if !errors.As(err, &conflict) || conflict.RecordID != legacy.ID {
		t.Fatalf("overlap with legacy row beyond first page = %v, want conflict naming %s", err, legacy.ID)
	}
}

// runCalendarGuardOuterTransactionContract writes a calendar record from inside
// an outer InTransaction (batch/import/copyLines paths). On MySQL the advisory
// lock must be borrowed from the root pool and released after commit.
func runCalendarGuardOuterTransactionContract(t *testing.T, db database.Executor, dialect database.Dialect) {
	t.Helper()
	ctx := context.Background()
	schema := calendarBookingSchema()
	schema.ID = "slot_booking_outer_tx"
	store := Store{DB: db, Dialect: dialect}
	service := collections.Service{Repository: store}
	if err := service.CreateSchema(ctx, schema); err != nil {
		t.Fatal(err)
	}
	var saved, second collections.Record
	err := service.InTransaction(ctx, func(tx collections.Service) error {
		var err error
		saved, err = tx.CreateRecord(ctx, schema.ID, map[string]any{
			"title": "Batch booking", "room": "r1",
			"starts_at": "2026-12-22T09:00:00Z", "ends_at": "2026-12-22T10:00:00Z",
		})
		if err != nil {
			return err
		}
		// A second write to the same calendar source inside the same outer
		// transaction (CSV import / batch / copyLines) must reuse the held
		// lock rather than opening a second connection and timing out.
		second, err = tx.CreateRecord(ctx, schema.ID, map[string]any{
			"title": "Batch booking 2", "room": "r1",
			"starts_at": "2026-12-22T11:00:00Z", "ends_at": "2026-12-22T12:00:00Z",
		})
		return err
	})
	if err != nil {
		t.Fatalf("calendar create inside outer transaction: %v", err)
	}
	if saved.ID == "" || second.ID == "" {
		t.Fatalf("calendar create inside outer transaction returned no record: %q %q", saved.ID, second.ID)
	}
}
