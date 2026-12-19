package tags_test

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// #region struct
type Product struct {
	ID    int64  `json:"id"`
	Name  string `json:"name" validate:"required,max=100"`
	Price int    `json:"price_cents"`
	Notes string `json:"-"` // never in JSON
}

// #endregion struct

func Example() {
	// #region json
	b, _ := json.Marshal(Product{ID: 1, Name: "Green tea", Price: 450, Notes: "supplier: X"})
	fmt.Println(string(b))
	// #endregion json

	// #region read
	field, _ := reflect.TypeFor[Product]().FieldByName("Name")
	fmt.Println(field.Tag.Get("json"), "|", field.Tag.Get("validate"))
	// #endregion read

	// Output:
	// {"id":1,"name":"Green tea","price_cents":450}
	// name | required,max=100
}
