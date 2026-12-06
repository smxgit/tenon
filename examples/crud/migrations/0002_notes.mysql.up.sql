-- Timestamps have a different type on each database, hence one file per
-- database (0002_notes.pg.up.sql, .mysql, .sqlite) instead of a common one.
CREATE TABLE notes (
	id VARCHAR(36) NOT NULL PRIMARY KEY,
	title VARCHAR(120) NOT NULL,
	body TEXT NOT NULL,
	created_at DATETIME(6) NOT NULL
);
CREATE INDEX notes_created ON notes (created_at);
