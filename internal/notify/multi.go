package notify

import (
	"context"
	"errors"
)

// Multi fans out each operational alert to all configured Senders and joins any
// delivery errors so one failing channel never prevents another from sending.
type Multi struct {
	Senders []Sender
}

func (m Multi) Send(ctx context.Context, msg Message) error {
	var errs []error
	sent := 0
	for _, s := range m.Senders {
		if s == nil {
			continue
		}
		sent++
		if err := s.Send(ctx, msg); err != nil {
			errs = append(errs, err)
		}
	}
	if sent == 0 {
		return errors.New("notify: no senders configured")
	}
	return errors.Join(errs...)
}
