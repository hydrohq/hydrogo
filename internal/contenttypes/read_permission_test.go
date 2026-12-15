package contenttypes

import "testing"

func TestAdminCollectionExposesEffectiveReadPermission(t *testing.T) {
	generic := Definition{ID: "tickets", Label: "Tickets"}
	if got := generic.AdminCollection().ReadPermission; got != "admin.content.read" {
		t.Fatalf("generic content type read_permission = %q, want admin.content.read", got)
	}
	custom := Definition{ID: "deals", Label: "Deals", Permissions: Permissions{Read: "deals.read"}}
	if got := custom.AdminCollection().ReadPermission; got != "deals.read" {
		t.Fatalf("custom read_permission = %q, want deals.read", got)
	}
}
