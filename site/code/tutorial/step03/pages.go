// #region head
package main

import (
	"context"

	"github.com/smxgit/tenon/web"
)

// #endregion head

// #region controller
// BookPages answers the HTML pages of the shelf. Each method says its
// route in a //tenon: comment; tenon generate turns them into code.
//
//tenon:controller
type BookPages struct {
	shelf *shelf
}

// BookID is the input of the routes that show one book: the {id} of the
// path, a number.
type BookID struct {
	ID int64 `path:"id"`
}

// List shows every book.
//
//tenon:get /
func (p *BookPages) List(_ context.Context, _ web.NoInput) (web.View, error) {
	return bookList(p.shelf.List()), nil
}

// Show shows one book, or answers 404 when there is none.
//
//tenon:get /books/{id}
func (p *BookPages) Show(_ context.Context, in BookID) (web.View, error) {
	b, ok := p.shelf.Get(in.ID)
	if !ok {
		return nil, web.NotFound("no book with this id")
	}
	return bookPage(b), nil
}

// #endregion controller
