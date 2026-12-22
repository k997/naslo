
CREATE TABLE instance_scope_grants (
	instance_uid TEXT NOT NULL CHECK (instance_uid GLOB 'pin-*' AND length(instance_uid) = 26),
	scope        TEXT NOT NULL CHECK (scope IN ('SharedConfig','SharedUsers','Process')),
	created_at   TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at   TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (instance_uid, scope)
);
