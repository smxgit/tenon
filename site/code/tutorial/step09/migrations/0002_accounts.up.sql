-- Accounts, and who added each book (an email).
CREATE TABLE users (
	id INTEGER PRIMARY KEY,
	email TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	created_at DATETIME NOT NULL
);
ALTER TABLE books ADD COLUMN added_by TEXT NOT NULL DEFAULT '';
