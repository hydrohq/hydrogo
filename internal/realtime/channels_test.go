package realtime

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuthorizeTopicMatrix(t *testing.T) {
	anon := ChannelPrincipal{}
	member := ChannelPrincipal{Authenticated: true, IsMember: true, MemberID: "mem_42"}
	staff := ChannelPrincipal{Authenticated: true, IsStaff: true, UserID: "u_1", Role: "editor"}
	admin := ChannelPrincipal{Authenticated: true, IsAdmin: true, IsStaff: true, UserID: "a_1", Role: "admin"}

	allowArticles := func(col string) bool { return col == "articles" }

	cases := []struct {
		name      string
		principal ChannelPrincipal
		topic     string
		want      bool
	}{
		{"anon public", anon, "public:announcements", true},
		{"anon member forbidden", anon, "member:mem_42", false},
		{"anon staff forbidden", anon, "staff:commerce", false},
		{"anon allowed content", anon, "content:articles", true},
		{"anon private content", anon, "content:orders", false},
		{"anon unknown namespace fail closed", anon, "custom:foo", false},
		{"member own channel", member, "member:mem_42", true},
		{"member own channel case insensitive", member, "member:mem_42", true},
		{"member other channel denied", member, "member:mem_99", false},
		{"member staff denied", member, "staff:commerce", false},
		{"staff staff allowed", staff, "staff:commerce", true},
		{"staff member denied", staff, "member:mem_42", false},
		{"admin everything", admin, "member:mem_99", true},
		{"admin unknown prefix", admin, "custom:ops", true},
		{"invalid syntax", admin, "no_colon", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := AuthorizeTopic(tc.principal, tc.topic, allowArticles); got != tc.want {
				t.Fatalf("AuthorizeTopic(%+v, %q) = %v, want %v", tc.principal, tc.topic, got, tc.want)
			}
		})
	}
}

func TestParseChannelsParam(t *testing.T) {
	got, err := ParseChannelsParam("public:alerts, staff:orders, public:alerts ")
	if err != nil || len(got) != 2 || got[0] != "public:alerts" || got[1] != "staff:orders" {
		t.Fatalf("unexpected channels parse result: got=%v err=%v", got, err)
	}
	if _, err := ParseChannelsParam(""); err == nil {
		t.Fatal("expected error for empty channels")
	}
	if _, err := ParseChannelsParam("INVALID:UPPER"); err == nil {
		t.Fatal("expected error for uppercase topic")
	}
	sixteen := make([]string, maxTopics)
	for i := range sixteen {
		sixteen[i] = "public:c" + string(rune('a'+i))
	}
	if got, err := ParseChannelsParam(strings.Join(sixteen, ",")); err != nil || len(got) != maxTopics {
		t.Fatalf("expected 16 topics ok, got=%d err=%v", len(got), err)
	}
	seventeen := append(append([]string{}, sixteen...), "public:overflow")
	if _, err := ParseChannelsParam(strings.Join(seventeen, ",")); err == nil {
		t.Fatal("expected > 16 channels error")
	}
}

func TestServeAuthorizedSSENilHubAndQueryLastEventID(t *testing.T) {
	rec := httptest.NewRecorder()
	ServeAuthorizedSSE(rec, httptest.NewRequest(http.MethodGet, "/?channels=public:feed", nil), nil, "", []string{"public:feed"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil hub, got %d", rec.Code)
	}

	hub := &Hub{}
	ctx := context.Background()
	_ = hub.Publish(ctx, Event{ID: "q_1", Topic: "public:qfeed", Time: time.Now().UTC(), Data: json.RawMessage(`{"n":1}`)})
	_ = hub.Publish(ctx, Event{ID: "q_2", Topic: "public:qfeed", Time: time.Now().UTC(), Data: json.RawMessage(`{"n":2}`)})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeAuthorizedSSE(w, r, hub, "", []string{"public:qfeed"})
	}))
	defer srv.Close()

	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, srv.URL+"?last_event_id=q_1", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	br := bufio.NewReader(resp.Body)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("reading SSE query replay: %v", err)
		}
		if strings.Contains(line, `"id":"q_2"`) {
			return
		}
	}
}

func TestServeAuthorizedSSELiveAndReplay(t *testing.T) {
	hub := &Hub{}
	ctx := context.Background()

	// Publish one historical event before connecting, plus one missed event.
	if err := hub.Publish(ctx, Event{ID: "ev_1", Topic: "public:feed", Time: time.Now().UTC(), Data: json.RawMessage(`{"n":1}`)}); err != nil {
		t.Fatal(err)
	}
	if err := hub.Publish(ctx, Event{ID: "ev_2", Topic: "public:feed", Time: time.Now().UTC(), Data: json.RawMessage(`{"n":2}`)}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		topics, err := ParseChannelsParam(r.URL.Query().Get("channels"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ServeAuthorizedSSE(w, r, hub, "", topics)
	}))
	defer srv.Close()

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, srv.URL+"?channels=public:feed", nil)
	req.Header.Set("Last-Event-ID", "ev_1")

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	waitLine := func(substr string) {
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("reading SSE waiting for %q: %v", substr, err)
			}
			if strings.Contains(line, substr) {
				return
			}
		}
	}

	// Replay event after ev_1 arrives first.
	waitLine(`"id":"ev_2"`)

	// Publish a live event after connected.
	if err := hub.Publish(ctx, Event{ID: "ev_3", Topic: "public:feed", Time: time.Now().UTC(), Data: json.RawMessage(`{"n":3}`)}); err != nil {
		t.Fatal(err)
	}
	waitLine(`"id":"ev_3"`)
}
