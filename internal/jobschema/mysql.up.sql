-- Tables of the jobs module (tenon add jobs). Times are Unix milliseconds.
CREATE TABLE tenon_jobs (
	id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
	name VARCHAR(64) NOT NULL,
	queue VARCHAR(64) NOT NULL,
	args LONGTEXT NOT NULL,
	state VARCHAR(16) NOT NULL,
	attempt INTEGER NOT NULL,
	max_attempts INTEGER NOT NULL,
	run_at BIGINT NOT NULL,
	locked_until BIGINT,
	locked_by VARCHAR(32),
	unique_key VARCHAR(255),
	last_error TEXT NOT NULL,
	traceparent VARCHAR(64) NOT NULL,
	created_at BIGINT NOT NULL,
	finished_at BIGINT
);
CREATE UNIQUE INDEX tenon_jobs_unique ON tenon_jobs (unique_key);
CREATE INDEX tenon_jobs_fetch ON tenon_jobs (queue, state, run_at);
CREATE INDEX tenon_jobs_lock ON tenon_jobs (state, locked_until);
CREATE INDEX tenon_jobs_finished ON tenon_jobs (finished_at);
CREATE TABLE tenon_schedules (
	name VARCHAR(64) NOT NULL PRIMARY KEY,
	last_slot BIGINT NOT NULL
);
