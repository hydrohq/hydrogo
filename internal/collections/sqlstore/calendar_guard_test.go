package sqlstore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"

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
