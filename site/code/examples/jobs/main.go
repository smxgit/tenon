// Command jobs is the example of the guide page "Background jobs".
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/jobs"
	"github.com/smxgit/tenon/starters/sqlite"
	"github.com/smxgit/tenon/web"
)

//go:embed config
var assets embed.FS

//go:embed migrations
var migrations embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// #region define
// Confirmation is what the job needs: stored as JSON with the job, so
// keep it small, an ID rather than the whole order.
type Confirmation struct {
	OrderID int64  `json:"order_id"`
	Email   string `json:"email"`
}

// sendConfirmation runs in the background. An error retries it later;
// it may run twice (an instance that dies while it runs), so it must be
// safe to repeat.
func (s *Shop) sendConfirmation(ctx context.Context, c Confirmation) error {
	if !strings.Contains(c.Email, "@") {
		return jobs.Cancel(fmt.Errorf("no valid address: %q", c.Email)) // retrying will not help
	}
	if err := s.mail.Send(c.Email, fmt.Sprintf("Order %d confirmed", c.OrderID)); err != nil {
		return jobs.RetryIn(time.Hour, err) // the server said: come back later
	}
	return nil
}

// #endregion define

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())
	db := a.Database(sqlite.Driver())
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	a.Migrations(sub)
	a.Install(jobs.Module(db)) // the queue, stored in the database
	q := a.Need[*jobs.Queue]()

	shop := &Shop{db: db, mail: outbox}
	shop.confirm = jobs.Define(q, "confirm-order", shop.sendConfirmation, jobs.OnQueue("mail"))
	jobs.Schedule(q, "purge-carts", "0 3 * * *", shop.purgeCarts) // every day at 3:00

	a.POST("/orders", shop.Order)
	a.POST("/orders/{id}/resend", shop.Resend)
	return nil
}

// #endregion wire

// Shop takes orders.
type Shop struct {
	db      *data.DB
	mail    *Outbox
	confirm *jobs.Job[Confirmation]
}

// OrderInput is the body of POST /orders.
type OrderInput struct {
	Email    string `json:"email" validate:"required,max=254"`
	Quantity int    `json:"quantity" validate:"min=1"`
}

// Created is the new order's ID.
type Created struct {
	ID int64 `json:"id"`
}

// #region enqueue
// Order saves the order and enqueues its confirmation in one transaction:
// if the order is not saved, no e-mail goes.
func (s *Shop) Order(ctx context.Context, in OrderInput) (Created, error) {
	var id int64
	err := s.db.Tx(ctx, func(ctx context.Context) error {
		var err error
		id, err = s.db.InsertID(ctx, "INSERT INTO orders (email, quantity, created_at) VALUES (?, ?, ?)", "id",
			in.Email, in.Quantity, time.Now())
		if err != nil {
			return err
		}
		if err := s.confirm.Enqueue(ctx, Confirmation{OrderID: id, Email: in.Email}); err != nil {
			return err
		}
		if in.Quantity > 10 {
			return web.Conflict("we sell at most 10 at a time") // rolls back the order and the job
		}
		return nil
	})
	return Created{ID: id}, err
}

// #endregion enqueue

// OrderID is the {id} of the path.
type OrderID struct {
	ID int64 `path:"id"`
}

// #region unique
// Resend enqueues the confirmation again, once: a second click while the
// first is waiting changes nothing.
func (s *Shop) Resend(ctx context.Context, in OrderID) (web.NoContent, error) {
	var email string
	if err := s.db.QueryRow(ctx, "SELECT email FROM orders WHERE id = ?", in.ID).Scan(&email); err != nil {
		return web.NoContent{}, err
	}
	err := s.confirm.Enqueue(ctx, Confirmation{OrderID: in.ID, Email: email},
		jobs.Unique(fmt.Sprint(in.ID)), jobs.In(time.Minute))
	if errors.Is(err, jobs.ErrDuplicate) {
		return web.NoContent{}, web.Conflict("a confirmation is already on its way")
	}
	return web.NoContent{}, err
}

// #endregion unique

// purgeCarts is a scheduled job: it runs once per slot, whatever the
// number of instances.
func (s *Shop) purgeCarts(ctx context.Context) error { return nil }

// outbox is the shop's mail server.
var outbox = &Outbox{}

// Outbox stands for a mail server: it fails when told to.
type Outbox struct {
	mu   sync.Mutex
	down bool
	sent []string
}

// Send sends one message, or fails while the server is down.
func (o *Outbox) Send(to, subject string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.down {
		return errors.New("421 service not available")
	}
	o.sent = append(o.sent, to+": "+subject)
	return nil
}
