
CREATE TABLE alert_outbox (
	id TEXT PRIMARY KEY CHECK (id GLOB 'ao-*' AND length(id) = 25),
	event_id TEXT NOT NULL UNIQUE CHECK (length(event_id) >= 8 AND length(event_id) <= 128),
	payload TEXT NOT NULL CHECK (length(payload) > 0 AND json_valid(payload)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE INDEX idx_alert_outbox_created ON alert_outbox (created_at);
