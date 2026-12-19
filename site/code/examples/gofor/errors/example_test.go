package errors_test

import (
	"errors"
	"fmt"
	"strconv"
)

// #region sentinel
// ErrNotFound is a value other code compares with errors.Is.
var ErrNotFound = errors.New("not found")

func findOrder(id int) (string, error) {
	if id != 1 {
		return "", ErrNotFound
	}
	return "order 1", nil
}

// #endregion sentinel

// #region wrap
func loadInvoice(id int) (string, error) {
	order, err := findOrder(id)
	if err != nil {
		// %w wraps err: the message grows, errors.Is still sees it.
		return "", fmt.Errorf("invoice of order %d: %w", id, err)
	}
	return "invoice for " + order, nil
}

// #endregion wrap

func Example_handle() {
	// #region handle
	invoice, err := loadInvoice(7)
	if err != nil {
		fmt.Println(err)
		fmt.Println(errors.Is(err, ErrNotFound))
	} else {
		fmt.Println(invoice)
	}
	// #endregion handle

	// Output:
	// invoice of order 7: not found
	// true
}

func Example_as() {
	// #region as
	_, err := strconv.Atoi("ten")
	var numErr *strconv.NumError
	if errors.As(err, &numErr) {
		fmt.Println(numErr.Func, numErr.Num)
	}
	// #endregion as

	// Output:
	// Atoi ten
}
