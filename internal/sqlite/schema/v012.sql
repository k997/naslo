CREATE TABLE audit_events_v12 (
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
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v12 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, 'UNKNOWN', actor,
		CASE WHEN action IN (
			'auth.login_failure',
			'credential.set','credential.reset','session.revoke',
			'principal.create','principal.delete','principal.disable','principal.enable',
			'role.grant','role.revoke','group.member_add','group.member_remove',
			'storage.destroy','space.destroy','snapshot.destroy','share.delete',
			'network.apply','system.power','system.update','config.restore'
		) THEN action ELSE 'legacy.record' END,
		'OK', COALESCE(target, ''), details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v12 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action);
