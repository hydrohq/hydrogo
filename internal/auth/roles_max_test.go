package auth

import "testing"

func TestRolesAndAPIKeyHelpersMax(t *testing.T) {
	if !ValidCustomRoleName("ops_manager") || !ValidCustomRoleName("v2") {
		t.Fatal("expected valid custom role names")
	}
	for _, bad := range []string{"", "A", "1role", "has-dash", "has space"} {
		if ValidCustomRoleName(bad) {
			t.Fatalf("expected invalid custom role name: %q", bad)
		}
	}
	if got := APIKeyUser(nil); got != nil {
		t.Fatalf("expected nil APIKeyUser for nil input, got %+v", got)
	}
	user := &User{ID: "u1", Role: RoleEditor, Active: true}
	if got := APIKeyUser(user); got == nil || got.ID != "u1" {
		t.Fatalf("unexpected APIKeyUser result: %+v", got)
	}
}
