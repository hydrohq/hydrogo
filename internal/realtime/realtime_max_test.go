package realtime

import (
	"context"
	"testing"
)

func TestChannelsAndRedisGuardsMax(t *testing.T) {
	if !ValidTopic("public:news") || !ValidTopic("member:m1") || ValidTopic("") || ValidTopic("bad topic!") {
		t.Fatal("unexpected ValidTopic behavior")
	}

	bus := NewRedisMessageBus(nil, "app")
	if bus.channel("t1", "public:news") != "app:hydro:realtime:t1:public:news" {
		t.Fatalf("unexpected channel: %q", bus.channel("t1", "public:news"))
	}
	if err := bus.Publish(context.Background(), "t1", "public:news", []byte("{}")); err == nil {
		t.Fatal("expected error for nil redis client Publish")
	}
	if _, err := bus.Subscribe(context.Background(), func(string, string, []byte) {}); err == nil {
		t.Fatal("expected error for nil redis client Subscribe")
	}

	// AuthorizeTopic coverage for namespaces.
	if !AuthorizeTopic(ChannelPrincipal{IsAdmin: true}, "unknown:x", nil) {
		t.Fatal("admin should access any valid topic")
	}
	if !AuthorizeTopic(ChannelPrincipal{}, "public:feed", nil) {
		t.Fatal("public topic should be open")
	}
	if !AuthorizeTopic(ChannelPrincipal{Authenticated: true, IsMember: true, MemberID: "m1"}, "member:m1", nil) {
		t.Fatal("owning member should match own topic")
	}
	if AuthorizeTopic(ChannelPrincipal{Authenticated: true, IsMember: true, MemberID: "m2"}, "member:m1", nil) {
		t.Fatal("other member must be denied")
	}
	if !AuthorizeTopic(ChannelPrincipal{Authenticated: true, IsStaff: true}, "staff:ops", nil) {
		t.Fatal("staff should access staff topic")
	}
	if !AuthorizeTopic(ChannelPrincipal{}, "content:posts", func(c string) bool { return c == "posts" }) {
		t.Fatal("allowContent callback should permit topic")
	}
	if AuthorizeTopic(ChannelPrincipal{}, "custom:secret", nil) {
		t.Fatal("unknown namespace must fail closed")
	}
	if _, err := ParseChannelsParam("  "); err == nil {
		t.Fatal("expected error for blank channels param")
	}
}
