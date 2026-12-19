-- The file key of a book's cover, empty when it has none.
ALTER TABLE books ADD COLUMN cover TEXT NOT NULL DEFAULT '';
