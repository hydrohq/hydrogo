package members

import (
	"context"
	"errors"
	"testing"
)

func TestMemberServiceGuardsMax(t *testing.T) {
	ctx := context.Background()
	var svc Service

	if err := svc.Revoke(ctx, "tok"); !errors.Is(err, ErrMemberSessionAbsent) {
		t.Fatalf("Revoke nil sessions = %v", err)
	}
	if err := svc.RevokeSessionByID(ctx, "m1", "s1"); !errors.Is(err, ErrMemberSessionAbsent) {
		t.Fatalf("RevokeSessionByID nil sessions = %v", err)
	}
	if err := svc.RevokeAllSessions(ctx, "m1"); !errors.Is(err, ErrMemberSessionAbsent) {
		t.Fatalf("RevokeAllSessions nil sessions = %v", err)
	}
	if _, err := svc.Stats(ctx); !errors.Is(err, ErrMemberRepoRequired) {
		t.Fatalf("Stats nil repo = %v", err)
	}
	if err := svc.UpdateEmail(ctx, "m1", "a@b.com"); !errors.Is(err, ErrMemberRepoRequired) {
		t.Fatalf("UpdateEmail nil repo = %v", err)
	}
	if err := svc.UpdatePassword(ctx, "m1", "ValidPass123!"); !errors.Is(err, ErrMemberRepoRequired) {
		t.Fatalf("UpdatePassword nil repo = %v", err)
	}
	if err := svc.DeleteMember(ctx, "m1"); !errors.Is(err, ErrMemberRepoRequired) {
		t.Fatalf("DeleteMember nil repo = %v", err)
	}
}
