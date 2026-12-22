CREATE TABLE notifications (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	uid TEXT NOT NULL UNIQUE CHECK (uid GLOB 'nt-*' AND length(uid) = 25),
	idempotency_key TEXT NOT NULL UNIQUE CHECK (length(idempotency_key) BETWEEN 1 AND 256),
	kind TEXT NOT NULL CHECK (kind IN ('ALERT','RECOVERY')),
	incident_key TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
	body TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 4096),
	severity TEXT NOT NULL CHECK (severity IN ('INFO','WARNING','ERROR','CRITICAL')),
	subject_ref TEXT NOT NULL DEFAULT '',
	recipient TEXT NOT NULL DEFAULT '',
	channel TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','SENDING','SENT','FAILED','EXPIRED')),
	attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
	occurrences INTEGER NOT NULL DEFAULT 1 CHECK (occurrences >= 1),
	last_alert_at TEXT NOT NULL CHECK (length(last_alert_at) = 30),
	next_attempt_at TEXT NOT NULL CHECK (length(next_attempt_at) = 30),
	lease_expires_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	read_at TEXT NOT NULL DEFAULT '',
	sent_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_notifications_due ON notifications (state, next_attempt_at);
CREATE INDEX idx_notifications_incident ON notifications (incident_key, kind, seq);
CREATE TABLE audit_events_v14 (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL CHECK (length(at) = 30),
	source TEXT NOT NULL CHECK (source IN ('WEB','API','CLI','SERVICE','SYSTEM','SCHEDULER','EXTERNAL','UNKNOWN')),
	actor_id TEXT,
	action TEXT NOT NULL CHECK (action IN (
		'auth.login_failure',
		'credential.set','credential.reset','session.revoke',
		'principal.create','principal.delete','principal.disable','principal.enable',
		'role.grant','role.revoke','group.member_add','group.member_remove',
		'storage.destroy','space.destroy','snapshot.destroy','share.delete',
		'network.apply','system.power','system.update','config.restore',
		'notify.requeue',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v14 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v14 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action);
