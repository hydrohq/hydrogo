package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSlackSendPostsTextPayload(t *testing.T) {
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	s := Slack{WebhookURL: srv.URL}
	if err := s.Send(context.Background(), Message{Title: "New order", Body: "ord_1"}); err != nil {
		t.Fatal(err)
	}
	if gotBody["text"] != "New order\nord_1" {
		t.Fatalf("text = %q", gotBody["text"])
	}
}

func TestSlackSendRejectsErrorAndEmptyConfig(t *testing.T) {
	if err := (Slack{}).Send(context.Background(), Message{Title: "x"}); err == nil {
		t.Fatal("expected error for empty Slack webhook")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("invalid_token"))
	}))
	defer srv.Close()

	if err := (Slack{WebhookURL: srv.URL}).Send(context.Background(), Message{Title: "x"}); err == nil {
		t.Fatal("expected error for 403 Slack response")
	}
}
