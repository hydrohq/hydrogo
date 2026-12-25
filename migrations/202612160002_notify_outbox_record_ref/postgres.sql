-- Correlate outbound notification_outbox rows with optional (collection_id, record_id).
ALTER TABLE notification_outbox ADD COLUMN IF NOT EXISTS collection_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notification_outbox ADD COLUMN IF NOT EXISTS record_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_notification_outbox_record
    ON notification_outbox(tenant_id, collection_id, record_id, next_attempt_at);
