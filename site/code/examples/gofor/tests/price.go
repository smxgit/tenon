// Package tests holds the code that the page "Tests" tests.
package tests

import "fmt"

// #region code
// Euros writes a price in cents as euros: 450 gives "4.50 €".
func Euros(cents int) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d €", sign, cents/100, cents%100)
}

// #endregion code
