package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	outboxstore "github.com/hydrohq/hydrogo/internal/outbox/sqlstore"
)

// contentEvents returns the writer that records content.created,
// content.updated and content.deleted in the outbox, in the transaction of
// the record change. It is nil (nothing is written, so the table cannot grow
// unread) unless a configured webhook subscribes to a content event.
func contentEvents(cfg config.Config, store outboxstore.Store) func(ctx context.Context, tx database.Executor, topic, aggregateID string, version int) error {
	if cfg.SafeMode || !subscribesToContent(cfg.Webhooks) {
		return nil
	}
	return func(ctx context.Context, tx database.Executor, topic, aggregateID string, version int) error {
		id := fmt.Sprintf("content-%s-%s-%d", strings.TrimPrefix(topic, "content."), aggregateID, version)
		if version == 0 {
			// A deleted record has no version; ids never repeat, but keep
			// events of a re-created id apart.
			random := make([]byte, 6)
			_, _ = rand.Read(random)
			id += hex.EncodeToString(random)
		}
		return store.Enqueue(ctx, tx, id, topic, aggregateID, 1)
	}
}

func subscribesToContent(webhooks []config.Webhook) bool {
	for _, webhook := range webhooks {
		for _, topic := range webhook.Topics {
			trimmed := strings.TrimSpace(topic)
			if strings.HasPrefix(trimmed, "content.") || trimmed == "*" || strings.HasPrefix(trimmed, "content:") {
				return true
			}
		}
	}
	return false
}

// siteEvents returns the writer that records site.updated in the outbox inside
// the site-mutation transaction when a configured webhook subscribes to site events.
func siteEvents(cfg config.Config, store outboxstore.Store) func(ctx context.Context, tx database.Executor, topic, key string) error {
	if cfg.SafeMode || !subscribesToSite(cfg.Webhooks) {
		return nil
	}
	return func(ctx context.Context, tx database.Executor, topic, key string) error {
		random := make([]byte, 12)
		_, _ = rand.Read(random)
		id := "site-" + hex.EncodeToString(random)
		return store.Enqueue(ctx, tx, id, topic, key, 1)
	}
}

func subscribesToSite(webhooks []config.Webhook) bool {
	for _, webhook := range webhooks {
		for _, topic := range webhook.Topics {
			trimmed := strings.TrimSpace(topic)
			if strings.HasPrefix(trimmed, "site.") || trimmed == "*" || strings.HasPrefix(trimmed, "site:") {
				return true
			}
		}
	}
	return false
}

// noteEventEmitter publishes content.note_added / content.note_assigned events
// into the outbox so webhooks and workflows can notify mentioned or assigned staff.
type noteEventEmitter struct {
	db      database.Executor
	store   outboxstore.Store
	enabled bool
}

func (e noteEventEmitter) EmitNoteEvent(ctx context.Context, topic, aggregateID string, _ map[string]any) error {
	if !e.enabled || e.db == nil {
		return nil
	}
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	id := "note-" + hex.EncodeToString(random)
	return e.store.Enqueue(ctx, e.db, id, topic, aggregateID, 1)
}
