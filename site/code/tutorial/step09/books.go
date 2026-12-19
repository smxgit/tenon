// #region head
package main

import (
	"context"
	"time"

	"github.com/smxgit/tenon/data"
)

// #endregion head

// #region book
// Book is a book on the shelf: a row of the table books. The db tags say
// that ID is the primary key and that CreatedAt is set when the book is
// inserted. AddedBy is the email of the account that added it; Cover is
// the key of its cover in the files store, "" when it has none.
type Book struct {
	ID        int64     `json:"id" db:",pk"`
	Title     string    `json:"title"`
	Author    string    `json:"author"`
	Year      int       `json:"year"`
	AddedBy   string    `json:"added_by"`
	Cover     string    `json:"-"`
	CreatedAt time.Time `json:"created_at" db:",created"`
}

// #endregion book

// #region repo
// BookRepo is the table books. tenon generate writes NewBookRepo, and the
// query of each method from its name.
//
//tenon:repository books
type BookRepo interface {
	data.CRUD[Book, int64]
	FindAllByOrderByCreatedAtDescIDDesc(ctx context.Context) ([]Book, error)
}

// #endregion repo
