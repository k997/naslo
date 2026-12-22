
CREATE TABLE id_allocator_state (
	singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
	high_water INTEGER NOT NULL DEFAULT 0 CHECK (high_water >= 0),
	"floor" INTEGER NOT NULL DEFAULT 0 CHECK ("floor" >= 0),
	frozen INTEGER NOT NULL CHECK (frozen IN (0,1)),
	freeze_reason TEXT NOT NULL DEFAULT ''
);
INSERT INTO id_allocator_state (singleton, high_water, "floor", frozen, freeze_reason)
	VALUES (1, 0, 0, 0, '');
CREATE TABLE id_allocations (
	numeric_id INTEGER PRIMARY KEY,
	reason TEXT NOT NULL CHECK (reason IN ('ALLOCATED','TOMBSTONED','IMPORTED','HISTORY_GAP')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
