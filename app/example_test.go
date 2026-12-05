package app_test

import (
	"context"
	"fmt"

	"github.com/smxgit/tenon/app"
)

type Pool struct{}

func (*Pool) Start(context.Context) error { fmt.Println("pool: open"); return nil }
func (*Pool) Stop(context.Context) error  { fmt.Println("pool: close"); return nil }

type Mailer struct{ pool *Pool }

func (*Mailer) Start(context.Context) error { fmt.Println("mailer: start"); return nil }
func (*Mailer) Stop(context.Context) error  { fmt.Println("mailer: stop"); return nil }

func Example() {
	l := app.New()

	// Wiring: plain function calls, shared values through the typed registry.
	pool := &Pool{}
	l.Add("pool", pool)
	l.Provide(pool)

	l.Add("mailer", &Mailer{pool: l.Need[*Pool]()})

	err := l.Run(context.Background(), func(context.Context) error {
		fmt.Println("serving")
		return nil
	})
	fmt.Println("err:", err)
	// Output:
	// pool: open
	// mailer: start
	// serving
	// mailer: stop
	// pool: close
	// err: <nil>
}
