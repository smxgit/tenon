package cache_test

import (
	"context"
	"fmt"
	"time"

	"github.com/smxgit/tenon/cache"
)

type Product struct{ Name string }

func ExampleNew() {
	products := cache.New[int, Product](cache.Options{TTL: time.Minute, MaxEntries: 10000})
	find := func(ctx context.Context, id int) (Product, error) {
		return products.Get(ctx, id, func(ctx context.Context) (Product, error) {
			fmt.Println("loading", id) // a query, in a real application
			return Product{Name: "lamp"}, nil
		})
	}
	p, _ := find(context.Background(), 7)
	p, _ = find(context.Background(), 7)
	fmt.Println(p.Name)
	// Output:
	// loading 7
	// lamp
}
