package mailer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewHTTPSenderValidation(t *testing.T) {
	if _, err := NewHTTPSender(HTTPConfig{Provider: "unknown", APIKey: "k", From: "a@example.test"}); err == nil {
		t.Fatal("expected unsupported provider error")
	}
	if _, err := NewHTTPSender(HTTPConfig{Provider: ProviderResend, From: "a@example.test"}); err == nil {
		t.Fatal("expected missing api_key error")
	}
	if _, err := NewHTTPSender(HTTPConfig{Provider: ProviderPostmark, APIKey: "k", From: "not-an-email"}); err == nil {
		t.Fatal("expected invalid from error")
	}
	if _, err := NewHTTPSender(HTTPConfig{Provider: ProviderResend, APIKey: "k", From: "a@example.test", EndpointURL: "http://remote.example.test/emails"}); err == nil {
		t.Fatal("expected non-localhost http endpoint error")
	}
}

func TestHTTPSenderResendSend(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"re_123"}`))
	}))
	defer srv.Close()

	sender, err := NewHTTPSender(HTTPConfig{
		Provider:    ProviderResend,
		APIKey:      "re_secret_123",
		From:        "noreply@example.test",
		EndpointURL: srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = sender.Send(context.Background(), Message{
		To:       "user@example.test",
		Subject:  "Welcome",
		Body:     "Hello",
		HTMLBody: "<p>Hello</p>",
		Attachments: []Attachment{
			{Filename: "hello.txt", ContentType: "text/plain", Data: []byte("abc")},
		},
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if gotAuth != "Bearer re_secret_123" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotBody["from"] != "noreply@example.test" || gotBody["subject"] != "Welcome" {
		t.Fatalf("unexpected payload: %#v", gotBody)
	}
	attachments, ok := gotBody["attachments"].([]any)
	if !ok || len(attachments) != 1 {
		t.Fatalf("unexpected attachments: %#v", gotBody["attachments"])
	}
	att := attachments[0].(map[string]any)
	if att["content"] != base64.StdEncoding.EncodeToString([]byte("abc")) {
		t.Fatalf("unexpected attachment content: %#v", att)
	}
}

func TestHTTPSenderPostmarkSendAndRedactsError(t *testing.T) {
	var gotToken string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-Postmark-Server-Token")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"Message":"bad token pm_secret_999"}`))
	}))
	defer srv.Close()

	sender, err := NewHTTPSender(HTTPConfig{
		Provider:    ProviderPostmark,
		APIKey:      "pm_secret_999",
		From:        "noreply@example.test",
		EndpointURL: srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = sender.Send(context.Background(), Message{
		To:      "user@example.test",
		Subject: "Test",
		Body:    "Hi",
	})
	if err == nil {
		t.Fatal("expected error for 422 response")
	}
	if strings.Contains(err.Error(), "pm_secret_999") {
		t.Fatalf("API key leaked in error: %v", err)
	}
	if gotToken != "pm_secret_999" {
		t.Fatalf("X-Postmark-Server-Token = %q", gotToken)
	}
	if gotBody["From"] != "noreply@example.test" || gotBody["To"] != "user@example.test" {
		t.Fatalf("unexpected Postmark payload: %#v", gotBody)
	}
}
