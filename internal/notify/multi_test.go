package notify

import (
	"context"
	"errors"
	"testing"
)

type stubNotifySender struct {
	sent []string
	err  error
}

func (s *stubNotifySender) Send(_ context.Context, msg Message) error {
	s.sent = append(s.sent, msg.Text())
	return s.err
}

func TestMultiSendFansOutAndJoinsErrors(t *testing.T) {
	okSender := &stubNotifySender{}
	failSender := &stubNotifySender{err: errors.New("boom")}

	m := Multi{Senders: []Sender{nil, failSender, okSender}}
	err := m.Send(context.Background(), Message{Title: "Alert", Body: "body"})
	if err == nil {
		t.Fatal("expected joined error from failing sender")
	}
	if len(okSender.sent) != 1 || okSender.sent[0] != "Alert\nbody" {
		t.Fatalf("expected second sender to still receive message, got %v", okSender.sent)
	}

	if err := (Multi{}).Send(context.Background(), Message{Title: "x"}); err == nil {
		t.Fatal("expected error when no senders are configured")
	}
}
