package context_test

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// #region slow
// fetchRates stands for a slow call: a database, another service. It
// stops as soon as ctx is done.
func fetchRates(ctx context.Context) (string, error) {
	select {
	case <-time.After(2 * time.Second): // the work
		return "1 EUR = 1.08 USD", nil
	case <-ctx.Done(): // the caller gave up
		return "", ctx.Err()
	}
}

// #endregion slow

func Example() {
	// #region timeout
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel() // always: it frees the timer

	_, err := fetchRates(ctx)
	fmt.Println(err)
	fmt.Println(errors.Is(err, context.DeadlineExceeded))
	// #endregion timeout

	// Output:
	// context deadline exceeded
	// true
}
