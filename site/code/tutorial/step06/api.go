package main

import (
	"context"

	"github.com/smxgit/tenon/web"
)

// #region api
// BookAPI answers the JSON API under /api/books.
//
//tenon:controller /api/books
type BookAPI struct {
	books BookRepo
}

// List returns every book, as JSON, the newest first.
//
//tenon:get /
func (c *BookAPI) List(ctx context.Context, _ web.NoInput) ([]Book, error) {
	return c.books.FindAllByOrderByCreatedAtDescIDDesc(ctx)
}

// #endregion api
