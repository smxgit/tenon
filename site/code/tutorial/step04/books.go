// #region head
package main

import (
	"slices"
	"sync"
)

// #endregion head

// #region book
// Book is a book on the shelf. The json tags name its fields in the API.
type Book struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Author string `json:"author"`
	Year   int    `json:"year"`
}

// #endregion book

// #region shelf
// shelf holds the books in memory. Its mutex lets several requests use it
// at the same time.
type shelf struct {
	mu    sync.Mutex
	books []Book
}

// newShelf returns a shelf holding books.
func newShelf(books []Book) *shelf {
	return &shelf{books: slices.Clone(books)}
}

// List returns every book.
func (s *shelf) List() []Book {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.books)
}

// Get returns the book with this id, and false when there is none.
func (s *shelf) Get(id int64) (Book, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.books {
		if b.ID == id {
			return b, true
		}
	}
	return Book{}, false
}

// #endregion shelf

// #region add
// Add puts b on the shelf with the next id, and returns it.
func (s *shelf) Add(b Book) Book {
	s.mu.Lock()
	defer s.mu.Unlock()
	b.ID = int64(len(s.books)) + 1
	s.books = append(s.books, b)
	return b
}

// #endregion add

// sample is the shelf until step 5 keeps books in a database.
var sample = []Book{
	{ID: 1, Title: "The Go Programming Language", Author: "Alan A. A. Donovan, Brian W. Kernighan", Year: 2015},
	{ID: 2, Title: "Learning Go", Author: "Jon Bodner", Year: 2024},
	{ID: 3, Title: "Concurrency in Go", Author: "Katherine Cox-Buday", Year: 2017},
}
