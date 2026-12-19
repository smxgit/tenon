// Command cache is the example of the guide page "The in-memory cache".
package main

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/cache"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region rates
// Rates asks a slow supplier for exchange rates, and keeps each answer
// for a minute.
type Rates struct {
	cache    *cache.Cache[string, float64]
	supplier func(ctx context.Context, currency string) (float64, error)
}

// NewRates returns rates kept for ttl, for 100 currencies at most.
func NewRates(ttl time.Duration, supplier func(context.Context, string) (float64, error)) *Rates {
	return &Rates{
		cache:    cache.New[string, float64](cache.Options{TTL: ttl, MaxEntries: 100}),
		supplier: supplier,
	}
}

// Rate returns the rate of currency: from the cache, or from the supplier
// on a miss. A hundred requests for USD at once make one call.
func (r *Rates) Rate(ctx context.Context, currency string) (float64, error) {
	return r.cache.Get(ctx, currency, func(ctx context.Context) (float64, error) {
		return r.supplier(ctx, currency)
	})
}

// #endregion rates

// calls counts the supplier's calls, for the example's tests.
var calls atomic.Int64

// supplier stands for another company's API: slow, and it knows few
// currencies.
func supplier(ctx context.Context, currency string) (float64, error) {
	calls.Add(1)
	select {
	case <-time.After(100 * time.Millisecond):
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	switch currency {
	case "USD":
		return 1.08, nil
	case "GBP":
		return 0.85, nil
	}
	return 0, errUnknown
}

var errUnknown = errors.New("unknown currency")

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())
	rates := NewRates(time.Minute, supplier)
	a.GET("/rates/{currency}", func(ctx context.Context, in Currency) (Rate, error) {
		v, err := rates.Rate(ctx, in.Code)
		if errors.Is(err, errUnknown) {
			return Rate{}, web.NotFound("no rate for " + in.Code)
		}
		return Rate{Currency: in.Code, Rate: v}, err
	})
	return nil
}

// #endregion wire

// Currency is the {currency} of the path.
type Currency struct {
	Code string `path:"currency" validate:"len=3"`
}

// Rate is the answer.
type Rate struct {
	Currency string  `json:"currency"`
	Rate     float64 `json:"rate"`
}
