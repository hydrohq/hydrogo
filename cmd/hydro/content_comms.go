package main

import (
	"context"
	"database/sql"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/notify"
)

type contentCommsAdapter struct {
	db    *sql.DB
	store notify.OutboxStore
}

func (c contentCommsAdapter) ListRecordCommunications(ctx context.Context, collectionID, recordID string, limit, offset int) ([]contenttypes.CommunicationEntry, int, error) {
	items, total, err := c.store.ListByRecord(ctx, c.db, collectionID, recordID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	out := make([]contenttypes.CommunicationEntry, 0, len(items))
	for _, it := range items {
		out = append(out, contenttypes.CommunicationEntry{
			ID:              it.ID,
			Channel:         it.Channel,
			Status:          it.Status,
			RecipientMasked: it.RecipientMasked,
			Subject:         it.Subject,
			TemplateKey:     it.TemplateKey,
			Category:        it.Category,
			Attempts:        it.Attempts,
			LastError:       it.LastError,
			Timestamp:       it.Timestamp,
			CanRetry:        it.CanRetry,
		})
	}
	return out, total, nil
}

func (c contentCommsAdapter) RetryRecordCommunication(ctx context.Context, collectionID, recordID, id string) error {
	return c.store.RetryByRecord(ctx, c.db, collectionID, recordID, id)
}
