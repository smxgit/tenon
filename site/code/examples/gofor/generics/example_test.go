package generics_test

import (
	"cmp"
	"fmt"
)

// #region func
// Largest works for any type whose values can be ordered: int, float64,
// string… T is a type parameter, cmp.Ordered its constraint.
func Largest[T cmp.Ordered](values []T) T {
	var max T
	for i, v := range values {
		if i == 0 || v > max {
			max = v
		}
	}
	return max
}

// #endregion func

// #region type
// Page is a page of results of any type.
type Page[T any] struct {
	Items []T
	Next  int
}

// #endregion type

func Example() {
	// #region call
	fmt.Println(Largest([]int{3, 9, 4}))
	fmt.Println(Largest([]string{"pear", "apple", "fig"}))

	p := Page[string]{Items: []string{"tea", "coffee"}, Next: 2}
	fmt.Println(len(p.Items), p.Next)
	// #endregion call

	// Output:
	// 9
	// pear
	// 2 2
}
