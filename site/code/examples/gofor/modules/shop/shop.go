// #region package
// Package shop is a package: the folder's .go files all start with this
// line.
package shop

import (
	"fmt"     // a package of the standard library
	"strings" // another one
)

// Product starts with a capital letter: other packages can use it.
type Product struct {
	Name  string
	price int // lowercase: only this package sees it
}

// New makes a product; it is how other packages set the price.
func New(name string, price int) Product {
	return Product{Name: strings.TrimSpace(name), price: price}
}

// Label is exported too.
func (p Product) Label() string {
	return fmt.Sprintf("%s, %s", p.Name, euros(p.price))
}

// euros is not exported: a detail of this package.
func euros(cents int) string {
	return fmt.Sprintf("%d.%02d €", cents/100, cents%100)
}

// #endregion package
