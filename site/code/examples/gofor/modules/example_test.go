package modules_test

import (
	"fmt"

	// #region import
	"github.com/smxgit/tenon/site/code/examples/gofor/modules/shop"
	// #endregion import
)

func Example() {
	// #region use
	tea := shop.New(" Green tea ", 450)
	fmt.Println(tea.Name)
	fmt.Println(tea.Label())
	// tea.price and shop.euros do not compile here: they are not exported.
	// #endregion use

	// Output:
	// Green tea
	// Green tea, 4.50 €
}
