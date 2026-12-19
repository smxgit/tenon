// Command files is the example of the guide page "Uploads and files".
package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/files"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(security.LoggedIn())
	a.Install(files.Module()) // the store, and the public zone served under /files
	a.Mount(&Shop{store: a.Need[*files.Store](), photos: map[int64]string{}, invoices: map[int64]invoice{}})
	return wireDemo(a)
}

// #endregion wire

// Shop keeps product photos (public) and order invoices (private).
//
//tenon:controller
type Shop struct {
	store *files.Store

	mu       sync.Mutex
	photos   map[int64]string  // product → key of its photo, public zone
	invoices map[int64]invoice // order → its invoice, private zone
}

// invoice is an order's invoice file and who may download it.
type invoice struct {
	key, owner string
}

// #region upload
// PhotoInput is the form that uploads a product's photo. A file field
// needs its largest size and the types it accepts, read from the content.
type PhotoInput struct {
	ID    int64      `path:"id"`
	Photo web.Upload `file:"photo" validate:"required,maxsize=2MB,types=image/png image/jpeg image/webp"`
}

// Photo is where a stored photo is served.
type Photo struct {
	URL string `json:"url"`
}

// SetPhoto stores the photo in the public zone, under a key the server
// chooses, and replaces the previous one.
//
//tenon:post /products/{id}/photo
func (s *Shop) SetPhoto(ctx context.Context, in PhotoInput) (Photo, error) {
	f, err := s.store.Save(ctx, in.Photo, files.Public)
	if err != nil {
		return Photo{}, err
	}
	s.mu.Lock()
	old := s.photos[in.ID]
	s.photos[in.ID] = f.Key
	s.mu.Unlock()
	if old != "" {
		if err := s.store.Delete(ctx, files.Public, old); err != nil {
			slog.WarnContext(ctx, "the previous photo stays", "key", old, "err", err)
		}
	}
	return Photo{URL: s.store.URL(f.Key)}, nil
}

// #endregion upload

// OrderID is the {id} of an order.
type OrderID struct {
	ID int64 `path:"id"`
}

// #region write
// MakeInvoice writes the order's invoice, a file the application makes,
// in the private zone: it has no URL.
//
//tenon:post /orders/{id}/invoice
func (s *Shop) MakeInvoice(ctx context.Context, in OrderID) (web.NoContent, error) {
	u, _ := security.CurrentUser(ctx)
	csv := fmt.Sprintf("order,total\n%d,42.00\n", in.ID)
	f, err := s.store.Write(ctx, files.Private, fmt.Sprintf("invoice-%d.csv", in.ID), "text/csv", strings.NewReader(csv))
	if err != nil {
		return web.NoContent{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invoices[in.ID] = invoice{key: f.Key, owner: u.ID}
	return web.NoContent{}, nil
}

// #endregion write

// #region download
// Invoice sends the invoice to its owner only: the handler checks, then
// Download sends the file.
//
//tenon:get /orders/{id}/invoice
func (s *Shop) Invoice(ctx context.Context, in OrderID) (web.View, error) {
	u, _ := security.CurrentUser(ctx)
	s.mu.Lock()
	inv, ok := s.invoices[in.ID]
	s.mu.Unlock()
	if !ok || inv.owner != u.ID {
		return nil, web.NotFound("no such invoice") // the same answer: no hint that it exists
	}
	return s.store.Download(ctx, files.Private, inv.key, files.As(fmt.Sprintf("invoice-%d.csv", in.ID)))
}

// #endregion download

// RemovePhoto deletes a product's photo.
//
//tenon:delete /products/{id}/photo
func (s *Shop) RemovePhoto(ctx context.Context, in OrderID) (web.NoContent, error) {
	s.mu.Lock()
	key := s.photos[in.ID]
	delete(s.photos, in.ID)
	s.mu.Unlock()
	if key == "" {
		return web.NoContent{}, web.NotFound("no photo")
	}
	return web.NoContent{}, s.store.Delete(ctx, files.Public, key) // a missing file is no error
}

// wireDemo adds a login for anyone, for the example's tests only.
func wireDemo(a *tenon.App) error {
	a.POST("/demo-login", func(ctx context.Context, in DemoUser) (web.NoContent, error) {
		return web.NoContent{}, security.SetUser(ctx, security.User{ID: in.ID})
	}, web.Public()) // never in an application
	return nil
}

// DemoUser is the body of POST /demo-login.
type DemoUser struct {
	ID string `json:"id" validate:"required"`
}
