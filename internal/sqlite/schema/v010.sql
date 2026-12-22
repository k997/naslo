CREATE TABLE metric_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	collected_at TEXT NOT NULL CHECK (length(collected_at) = 30),
	cpu_usage_pct REAL,
	mem_total_bytes INTEGER NOT NULL CHECK (mem_total_bytes >= 0),
	mem_available_bytes INTEGER NOT NULL CHECK (mem_available_bytes >= 0),
	temp_max_celsius REAL,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE INDEX idx_metric_samples_collected_at ON metric_samples(collected_at);
