CREATE TABLE provider_instances (
	id TEXT PRIMARY KEY CHECK (id GLOB 'pin-*' AND length(id) = 26),
	provider TEXT NOT NULL CHECK (length(provider) BETWEEN 1 AND 64),
	backend_identity TEXT NOT NULL CHECK (length(backend_identity) BETWEEN 1 AND 256),
	creation TEXT NOT NULL CHECK (creation IN ('NASCreated','External')),
	creation_marker TEXT NOT NULL DEFAULT '' CHECK (length(creation_marker) <= 256),
	identity_state TEXT NOT NULL CHECK (identity_state IN ('Confirmed','Disputed')),
	observed_identity TEXT NOT NULL DEFAULT '' CHECK (length(observed_identity) <= 256),
	dispute_reason TEXT NOT NULL DEFAULT '' CHECK (length(dispute_reason) <= 64),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (creation = 'NASCreated' OR creation_marker = ''),
	CHECK (identity_state = 'Confirmed' OR observed_identity <> '')
);
CREATE UNIQUE INDEX idx_provider_instances_backend_identity ON provider_instances (provider, backend_identity);
