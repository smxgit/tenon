package main

import (
	"context"
	"time"

	"github.com/smxgit/tenon/data"
)

// #region entity
// Product is a row of the table products: a field per column, the
// column named in snake_case (PriceCents is price_cents).
type Product struct {
	ID         int64 `db:",pk"` // the primary key, given by the database
	Name       string
	PriceCents int
	Stock      int
	Version    int64     `db:",version"` // raised by each Update
	CreatedAt  time.Time `db:",created"` // set by Insert
	UpdatedAt  time.Time `db:",updated"` // set by Insert and Update
}

// #endregion entity

// #region repo
// ProductRepo is the table products. tenon generate writes NewProductRepo
// and every method, from the method names.
//
//tenon:repository products
type ProductRepo interface {
	data.CRUD[Product, int64] // FindByID, FindAll, Insert, Update, Save, DeleteByID, Count, ExistsByID

	// WHERE price_cents < ? ORDER BY price_cents
	FindByPriceCentsLessThanOrderByPriceCents(ctx context.Context, max int) ([]Product, error)
	// WHERE stock > ?, one page of results
	FindByStockGreaterThanOrderByName(ctx context.Context, min int, p data.Page) (data.Slice[Product], error)
	// SELECT count(*) WHERE stock = ?
	CountByStock(ctx context.Context, stock int) (int64, error)

	// Any SQL, when a name would be too long:
	//
	//tenon:query SELECT * FROM products WHERE name LIKE ? ESCAPE '!' ORDER BY name
	Search(ctx context.Context, pattern string) ([]Product, error)
}

// #endregion repo

// #region order
// Order is a row of the table orders.
type Order struct {
	ID        int64 `db:",pk"`
	ProductID int64
	Quantity  int
	CreatedAt time.Time `db:",created"`
}

// OrderRepo is the table orders.
//
//tenon:repository orders
type OrderRepo interface {
	data.CRUD[Order, int64]
}

// #endregion order
