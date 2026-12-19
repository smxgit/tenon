// #region head
package main

// #endregion head

// #region book
// Book is a book on the shelf.
type Book struct {
	ID     int64
	Title  string
	Author string
	Year   int
}

// #endregion book

// #region sample
// sample is the shelf until step 5 keeps books in a database.
var sample = []Book{
	{ID: 1, Title: "The Go Programming Language", Author: "Alan A. A. Donovan, Brian W. Kernighan", Year: 2015},
	{ID: 2, Title: "Learning Go", Author: "Jon Bodner", Year: 2024},
	{ID: 3, Title: "Concurrency in Go", Author: "Katherine Cox-Buday", Year: 2017},
}

// #endregion sample
