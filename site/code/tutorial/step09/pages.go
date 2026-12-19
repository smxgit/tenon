// #region head
package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/files"
	"github.com/smxgit/tenon/sse"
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
	files *files.Store
	hub   *sse.Hub
}

// BookID is the input of the routes that show one book: the {id} of the
// path, a number.
type BookID struct {
	ID int64 `path:"id"`
}

// #region list
// List shows the form and every book, the newest first, in a page that
// listens to the changes of the shelf.
//
//tenon:get /
func (p *BookPages) List(ctx context.Context, _ web.NoInput) (web.View, error) {
	v, err := p.shelf(ctx, BookInput{}, nil)
	if err != nil {
		return nil, err
	}
	return live(v), nil
}

// shelf renders the list page with the form's content and problems.
func (p *BookPages) shelf(ctx context.Context, in BookInput, problems map[string]string) (web.View, error) {
	books, err := p.books.FindAllByOrderByCreatedAtDescIDDesc(ctx)
	if err != nil {
		return nil, err
	}
	return shelf(books, currentEmail(ctx), p.files, in, problems), nil
}

// #endregion list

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
	// Cover is optional; Tenon checks its size and, from its content, its
	// type before Create runs.
	Cover web.Upload `file:"cover" validate:"maxsize=5MB,types=image/png image/jpeg image/webp"`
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
// Create adds the book. Under htmx it answers the list again, with an
// empty form; otherwise it goes back to the list. When the form has
// problems, it is shown again with them.
//
//tenon:post /books
func (p *BookPages) Create(ctx context.Context, in BookInput) (web.View, error) {
	if problems := in.problems(); len(problems) > 0 {
		v, err := p.shelf(ctx, in, problems)
		return web.WithStatus(v, http.StatusUnprocessableEntity), err
	}
	b := Book{Title: in.Title, Author: in.Author, Year: in.Year, AddedBy: currentEmail(ctx)}
	if !in.Cover.IsZero() {
		f, err := p.files.Save(ctx, in.Cover, files.Public)
		if err != nil {
			return nil, err
		}
		b.Cover = f.Key
	}
	if err := p.books.Insert(ctx, &b); err != nil {
		if b.Cover != "" {
			p.files.Delete(ctx, files.Public, b.Cover) // the book is not there: neither is its cover
		}
		return nil, err
	}
	p.changed(ctx)
	if web.IsHTMX(ctx) {
		return p.shelf(ctx, BookInput{}, nil)
	}
	return web.Redirect("/"), nil
}

// #endregion form

// #region delete
// Delete removes a book, if the account that asks added it. Under htmx
// it answers nothing, and htmx removes the book's line; otherwise it goes
// back to the list.
//
//tenon:post /books/{id}/delete
func (p *BookPages) Delete(ctx context.Context, in BookID) (web.View, error) {
	b, err := p.books.FindByID(ctx, in.ID)
	if errors.Is(err, data.ErrNotFound) {
		return nil, web.NotFound("no book with this id")
	}
	if err != nil {
		return nil, err
	}
	if b.AddedBy != currentEmail(ctx) {
		return nil, web.Forbidden("only the person who added a book can delete it")
	}
	if err := p.books.DeleteByID(ctx, in.ID); err != nil {
		return nil, err
	}
	if b.Cover != "" {
		if err := p.files.Delete(ctx, files.Public, b.Cover); err != nil {
			return nil, err
		}
	}
	p.changed(ctx)
	if web.IsHTMX(ctx) {
		return web.ViewFunc(func(context.Context, io.Writer) error { return nil }), nil
	}
	return web.Redirect("/"), nil
}

// #endregion delete

// #region live
// Events is the stream of the shelf's changes. Only logged-in accounts
// may open it, as every route; the handler chooses the topic.
//
//tenon:get /events
func (p *BookPages) Events(ctx context.Context, _ web.NoInput) (web.View, error) {
	return p.hub.Subscribe(ctx, "books")
}

// Books is the list alone, which a page reloads when the shelf changes.
//
//tenon:get /books/list
func (p *BookPages) Books(ctx context.Context, _ web.NoInput) (web.View, error) {
	books, err := p.books.FindAllByOrderByCreatedAtDescIDDesc(ctx)
	if err != nil {
		return nil, err
	}
	return bookItems(books, currentEmail(ctx), p.files), nil
}

// changed tells the open pages that the shelf changed. The book is saved
// already: a page that misses the signal shows it at its next reload.
func (p *BookPages) changed(ctx context.Context) {
	p.hub.Publish(ctx, "books", sse.Signal("books-changed"))
}

// #endregion live
