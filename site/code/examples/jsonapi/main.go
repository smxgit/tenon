// Command jsonapi is the example of the guide page "JSON APIs and
// OpenAPI".
package main

import (
	"context"
	"slices"
	"strconv"
	"sync"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public()) // a real API requires a rule: see Routing
	api := &ProductAPI{products: newProducts()}
	a.Mount(api)
	return nil
}

// #endregion wire

// #region types
// Product is what the API sends: the json tags name its fields.
type Product struct {
	ID    int64    `json:"id"`
	Name  string   `json:"name"`
	Price int      `json:"price_cents"`
	Tags  []string `json:"tags,omitempty"`
}

// NewProduct is the body of POST /api/products. Fields without a
// source tag (path, query, form, header, cookie, file) are read from
// the JSON body.
type NewProduct struct {
	Name  string   `json:"name" validate:"required,max=100"`
	Price int      `json:"price_cents" validate:"min=0"`
	Tags  []string `json:"tags"`
}

// ProductID is the {id} of the path.
type ProductID struct {
	ID int64 `path:"id"`
}

// NewPrice mixes the path and the body.
type NewPrice struct {
	ID    int64 `path:"id"`
	Price int   `json:"price_cents" validate:"min=0"`
}

// #endregion types

// #region api
// ProductAPI is the products' JSON API.
//
//tenon:controller /api/products
type ProductAPI struct {
	products *Products
}

// List answers GET /api/products.
//
//tenon:get /
func (c *ProductAPI) List(ctx context.Context, _ web.NoInput) ([]Product, error) {
	return c.products.all(), nil
}

// Get answers GET /api/products/{id}.
//
//tenon:get /{id}
func (c *ProductAPI) Get(ctx context.Context, in ProductID) (Product, error) {
	p, ok := c.products.find(in.ID)
	if !ok {
		return Product{}, web.NotFound("no such product")
	}
	return p, nil
}

// Create answers POST /api/products with 201 and the new product.
//
//tenon:post /
func (c *ProductAPI) Create(ctx context.Context, in NewProduct) (web.Created[Product], error) {
	p := c.products.add(Product{Name: in.Name, Price: in.Price, Tags: in.Tags})
	web.SetHeader(ctx, "Location", "/api/products/"+strconv.FormatInt(p.ID, 10))
	return web.Created[Product]{Value: p}, nil
}

// SetPrice answers PUT /api/products/{id}/price.
//
//tenon:put /{id}/price
func (c *ProductAPI) SetPrice(ctx context.Context, in NewPrice) (Product, error) {
	p, ok := c.products.setPrice(in.ID, in.Price)
	if !ok {
		return Product{}, web.NotFound("no such product")
	}
	return p, nil
}

// Delete answers DELETE /api/products/{id} with 204 and no body.
//
//tenon:delete /{id}
func (c *ProductAPI) Delete(ctx context.Context, in ProductID) (web.NoContent, error) {
	c.products.remove(in.ID)
	return web.NoContent{}, nil
}

// #endregion api

// Products keeps the products in memory.
type Products struct {
	mu   sync.Mutex
	next int64
	list []Product
}

func newProducts() *Products {
	p := &Products{}
	p.add(Product{Name: "Green tea", Price: 450, Tags: []string{"tea"}})
	p.add(Product{Name: "Espresso", Price: 320})
	return p
}

func (p *Products) add(x Product) Product {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next++
	x.ID = p.next
	p.list = append(p.list, x)
	return x
}

func (p *Products) all() []Product {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.list)
}

func (p *Products) find(id int64) (Product, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.list, func(x Product) bool { return x.ID == id })
	if i < 0 {
		return Product{}, false
	}
	return p.list[i], true
}

func (p *Products) setPrice(id int64, price int) (Product, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.list, func(x Product) bool { return x.ID == id })
	if i < 0 {
		return Product{}, false
	}
	p.list[i].Price = price
	return p.list[i], true
}

func (p *Products) remove(id int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = slices.DeleteFunc(p.list, func(x Product) bool { return x.ID == id })
}
