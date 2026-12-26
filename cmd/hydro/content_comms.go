package main

import (
	"context"
	"database/sql"
	"sort"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/notify"
)

type contentCommsAdapter struct {
	db      *sql.DB
	store   notify.OutboxStore
	inbound *contenttypes.InboundCommStore
}

func (c contentCommsAdapter) ListRecordCommunications(ctx context.Context, collectionID, recordID string, limit, offset int) ([]contenttypes.CommunicationEntry, int, error) {
	fetchLimit := limit + offset
	if fetchLimit < 20 {
		fetchLimit = 20
	}
	if fetchLimit > 100 {
		fetchLimit = 100
	}
	items, outTotal, err := c.store.ListByRecord(ctx, c.db, collectionID, recordID, fetchLimit, 0)
	if err != nil {
		return nil, 0, err
	}
	merged := make([]contenttypes.CommunicationEntry, 0, len(items))
	for _, it := range items {
		merged = append(merged, contenttypes.CommunicationEntry{
			ID:              it.ID,
			Channel:         it.Channel,
			Direction:       "outbound",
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
	total := outTotal
	if c.inbound != nil {
		inItems, inTotal, inErr := c.inbound.ListByRecord(ctx, collectionID, recordID, fetchLimit)
		if inErr != nil {
			return nil, 0, inErr
		}
		merged = append(merged, inItems...)
		total += inTotal
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].Timestamp > merged[j].Timestamp
	})
	if offset >= len(merged) {
		return []contenttypes.CommunicationEntry{}, total, nil
	}
	end := offset + limit
	if end > len(merged) {
		end = len(merged)
	}
	return merged[offset:end], total, nil
}

func (c contentCommsAdapter) RetryRecordCommunication(ctx context.Context, collectionID, recordID, id string) error {
	return c.store.RetryByRecord(ctx, c.db, collectionID, recordID, id)
}
