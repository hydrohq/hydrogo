-- Correlate outbound notification_outbox rows with optional (collection_id, record_id).
ALTER TABLE notification_outbox ADD COLUMN collection_id VARCHAR(128) NOT NULL DEFAULT '';
ALTER TABLE notification_outbox ADD COLUMN record_id VARCHAR(128) NOT NULL DEFAULT '';
CREATE INDEX idx_notification_outbox_record
    ON notification_outbox(tenant_id, collection_id, record_id, next_attempt_at);
