package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscordSendPostsContentAndAcceptsNoContent(t *testing.T) {
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	d := Discord{WebhookURL: srv.URL}
	if err := d.Send(context.Background(), Message{Title: "New order", Body: "ord_2"}); err != nil {
		t.Fatal(err)
	}
	if gotBody["content"] != "New order\nord_2" {
		t.Fatalf("content = %q", gotBody["content"])
	}
}

func TestDiscordSendRejectsErrorAndEmptyConfig(t *testing.T) {
	if err := (Discord{}).Send(context.Background(), Message{Title: "x"}); err == nil {
		t.Fatal("expected error for empty Discord webhook")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"Cannot send an empty message"}`))
	}))
	defer srv.Close()

	if err := (Discord{WebhookURL: srv.URL}).Send(context.Background(), Message{Title: "x"}); err == nil {
		t.Fatal("expected error for 400 Discord response")
	}
}
