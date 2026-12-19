CREATE TABLE orders (
	id INTEGER PRIMARY KEY,
	product_id INTEGER NOT NULL REFERENCES products (id),
	quantity INTEGER NOT NULL,
	created_at DATETIME NOT NULL
);
