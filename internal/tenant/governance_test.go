package tenant

import (
	"context"
	"errors"
	"testing"
)

func TestLifecycleTransitionIsCompareAndSet(t *testing.T) {
	db := openGovernanceTestDB(t)
	ctx := context.Background()

	if err := UpsertGovernance(ctx, db, "sqlite", DefaultGovernance("tenant_cas")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	loaded, err := GetGovernanceStrict(ctx, db, "sqlite", "tenant_cas")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.Version != 0 {
		t.Fatalf("new row version = %d, want 0", loaded.Version)
	}

	suspended, err := TransitionLifecycle(ctx, db, "sqlite", "tenant_cas", LifecycleTransition{
		From: []string{LifecycleActive}, To: LifecycleSuspended, ExpectedVersion: loaded.Version,
	})
	if err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if suspended.LifecycleState != LifecycleSuspended {
		t.Fatalf("state = %q, want suspended", suspended.LifecycleState)
	}
	if suspended.Version != loaded.Version+1 {
		t.Fatalf("version = %d, want %d", suspended.Version, loaded.Version+1)
	}

	// The stale version must not be able to move the row again.
	if _, err := TransitionLifecycle(ctx, db, "sqlite", "tenant_cas", LifecycleTransition{
		From: []string{LifecycleActive, LifecycleSuspended}, To: LifecycleArchived, ExpectedVersion: loaded.Version,
	}); !errors.Is(err, ErrLifecycleConflict) {
		t.Fatalf("stale transition error = %v, want ErrLifecycleConflict", err)
	}

	// A wrong source state is refused even with the current version.
	current, err := GetGovernanceStrict(ctx, db, "sqlite", "tenant_cas")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if _, err := TransitionLifecycle(ctx, db, "sqlite", "tenant_cas", LifecycleTransition{
		From: []string{LifecycleActive}, To: LifecycleArchived, ExpectedVersion: current.Version,
	}); !errors.Is(err, ErrLifecycleConflict) {
		t.Fatalf("wrong source error = %v, want ErrLifecycleConflict", err)
	}

	archived, err := TransitionLifecycle(ctx, db, "sqlite", "tenant_cas", LifecycleTransition{
		From: []string{LifecycleSuspended}, To: LifecycleArchived, ExpectedVersion: current.Version,
	})
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if archived.ArchivedAt == nil {
		t.Fatal("archiving must stamp archived_at")
	}

	// Leaving the archived state keeps the timestamp: retention relies on it.
	restored, err := TransitionLifecycle(ctx, db, "sqlite", "tenant_cas", LifecycleTransition{
		From: []string{LifecycleArchived}, To: LifecycleActive, ExpectedVersion: archived.Version,
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.ArchivedAt == nil || !restored.ArchivedAt.Equal(*archived.ArchivedAt) {
		t.Fatalf("archive timestamp must survive restore: %v -> %v", archived.ArchivedAt, restored.ArchivedAt)
	}
}

func TestUpsertStampsArchivedAtOnceAndNeverClearsIt(t *testing.T) {
	db := openGovernanceTestDB(t)
	ctx := context.Background()

	gov := DefaultGovernance("tenant_archive")
	gov.LifecycleState = LifecycleArchived
	gov.EffectiveState = LifecycleArchived
	if err := UpsertGovernance(ctx, db, "sqlite", gov); err != nil {
		t.Fatalf("archive upsert: %v", err)
	}
	archived, err := GetGovernanceStrict(ctx, db, "sqlite", "tenant_archive")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if archived.ArchivedAt == nil {
		t.Fatal("explicit archived state must stamp archived_at")
	}

	stamp := *archived.ArchivedAt
	archived.LifecycleState = LifecycleActive
	archived.EffectiveState = LifecycleActive
	archived.ArchivedAt = nil
	if err := UpsertGovernance(ctx, db, "sqlite", archived); err != nil {
		t.Fatalf("restore upsert: %v", err)
	}
	again, err := GetGovernanceStrict(ctx, db, "sqlite", "tenant_archive")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if again.ArchivedAt == nil || !again.ArchivedAt.Equal(stamp) {
		t.Fatalf("archived_at must be kept, got %v want %s", again.ArchivedAt, stamp)
	}
}

func TestGetGovernanceStrictDoesNotHideReadFailure(t *testing.T) {
	db := openGovernanceTestDB(t)
	ctx := context.Background()

	if _, err := GetGovernanceStrict(ctx, db, "sqlite", "missing"); !errors.Is(err, ErrGovernanceNotFound) {
		t.Fatalf("missing row error = %v, want ErrGovernanceNotFound", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := GetGovernanceStrict(ctx, db, "sqlite", "tenant_cas"); err == nil {
		t.Fatal("a database failure must be returned, not masked with defaults")
	}
}
