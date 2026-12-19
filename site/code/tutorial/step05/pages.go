// #region head
package main

import (
	"context"
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/web"
)

// #endregion head

// #region controller
// BookPages answers the HTML pages of the shelf. Each method says its
// route in a //tenon: comment; tenon generate turns them into code.
//
//tenon:controller
type BookPages struct {
	books BookRepo
}

// BookID is the input of the routes that show one book: the {id} of the
// path, a number.
type BookID struct {
	ID int64 `path:"id"`
}

// List shows every book, the newest first.
//
//tenon:get /
func (p *BookPages) List(ctx context.Context, _ web.NoInput) (web.View, error) {
	books, err := p.books.FindAllByOrderByCreatedAtDescIDDesc(ctx)
	if err != nil {
		return nil, err
	}
	return bookList(books), nil
}

// Show shows one book, or answers 404 when there is none.
//
//tenon:get /books/{id}
func (p *BookPages) Show(ctx context.Context, in BookID) (web.View, error) {
	b, err := p.books.FindByID(ctx, in.ID)
	if errors.Is(err, data.ErrNotFound) {
		return nil, web.NotFound("no book with this id")
	}
	if err != nil {
		return nil, err
	}
	return bookPage(b), nil
}

// #endregion controller

// #region input
// BookInput is the form that adds a book. tenon generate writes the code
// that reads it from the request; "trim" removes the spaces around.
type BookInput struct {
	Title  string `form:"title" validate:"trim"`
	Author string `form:"author" validate:"trim"`
	Year   int    `form:"year"`
}

// problems returns what is wrong with the form, by field; none means it
// is valid.
func (in BookInput) problems() map[string]string {
	p := map[string]string{}
	if in.Title == "" {
		p["title"] = "is required"
	} else if utf8.RuneCountInString(in.Title) > 200 {
		p["title"] = "must be at most 200 characters"
	}
	if in.Author == "" {
		p["author"] = "is required"
	} else if utf8.RuneCountInString(in.Author) > 200 {
		p["author"] = "must be at most 200 characters"
	}
	if in.Year < 1450 || in.Year > 2100 {
		p["year"] = "must be between 1450 and 2100"
	}
	return p
}

// #endregion input

// #region form
// New shows the empty form.
//
//tenon:get /books/new
func (p *BookPages) New(_ context.Context, _ web.NoInput) (web.View, error) {
	return bookForm(BookInput{}, nil), nil
}

// Create adds the book and goes back to the list, or shows the form again
// with its problems.
//
//tenon:post /books
func (p *BookPages) Create(ctx context.Context, in BookInput) (web.View, error) {
	if problems := in.problems(); len(problems) > 0 {
		return web.WithStatus(bookForm(in, problems), http.StatusUnprocessableEntity), nil
	}
	b := Book{Title: in.Title, Author: in.Author, Year: in.Year}
	if err := p.books.Insert(ctx, &b); err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}

// #endregion form
