-- The books table: one row per book. SQLite gives id when a book is
-- inserted without one.
CREATE TABLE books (
	id INTEGER PRIMARY KEY,
	title TEXT NOT NULL,
	author TEXT NOT NULL,
	year INTEGER NOT NULL,
	created_at DATETIME NOT NULL
);
