package interfaces_test

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// #region define
// Notifier is an interface: any type with this method is one.
type Notifier interface {
	Notify(message string) error
}

// Email and Log do not say they implement Notifier: they have the method.
type Email struct{ To string }

func (e Email) Notify(message string) error {
	fmt.Printf("mail to %s: %s\n", e.To, message)
	return nil
}

type Log struct{ W io.Writer }

func (l Log) Notify(message string) error {
	_, err := fmt.Fprintln(l.W, "log:", message)
	return err
}

// #endregion define

// #region use
// orderShipped works with any Notifier.
func orderShipped(n Notifier, id int) error {
	return n.Notify(fmt.Sprintf("order %d shipped", id))
}

// #endregion use

func Example() {
	// #region call
	orderShipped(Email{To: "ada@example.com"}, 1)
	orderShipped(Log{W: os.Stdout}, 2)

	var b strings.Builder // a strings.Builder is an io.Writer too
	orderShipped(Log{W: &b}, 3)
	fmt.Print(b.String())
	// #endregion call

	// Output:
	// mail to ada@example.com: order 1 shipped
	// log: order 2 shipped
	// log: order 3 shipped
}
