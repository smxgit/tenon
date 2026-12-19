package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/web"
)

// #region unit
// A handler is a function: no server, no HTTP.
func TestPrice(t *testing.T) {
	for _, c := range []struct {
		in   PriceInput
		want int
	}{
		{PriceInput{Cents: 450, Quantity: 2}, 900},
		{PriceInput{Cents: 1000, Quantity: 1, Coupon: "ten"}, 900},
	} {
		got, err := price(t.Context(), c.in)
		if err != nil || got.TotalCents != c.want {
			t.Errorf("price(%+v) = %v, %v; want %d", c.in, got, err, c.want)
		}
	}
	var e *web.Error
	if _, err := price(t.Context(), PriceInput{Cents: 1, Quantity: 1, Coupon: "FREE"}); !errors.As(err, &e) || e.Status != 422 {
		t.Errorf("unknown coupon: %v", err)
	}
}

// #endregion unit

// #region start
// start runs the whole application on random ports, as in production
// but with the dev profile, and stops it when the test ends.
func start(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- tenon.RunContext(ctx, wire,
			tenon.Embed(assets),
			tenon.WithConfig(config.Options{
				Env:        []string{"TENON_PROFILE=dev"},
				Args:       []string{"--server.addr=127.0.0.1:0", "--management.addr=127.0.0.1:0"},
				SecretDirs: []string{},
			}),
			tenon.WithLogOutput(io.Discard),
			tenon.OnListen(func(app, _ net.Addr) { addrs <- app.String() }),
		)
	}()
	select {
	case a := <-addrs:
		t.Cleanup(func() {
			cancel()
			if err := <-done; err != nil {
				t.Errorf("shutdown: %v", err)
			}
		})
		return "http://" + a
	case err := <-done:
		t.Fatalf("startup: %v", err)
		return ""
	}
}

// #endregion start

// #region http
// Through HTTP: the binding of the query, validation and the JSON.
func TestPriceAPI(t *testing.T) {
	base := start(t)
	for _, c := range []struct {
		query  string
		status int
		body   string
	}{
		{"cents=450&quantity=2", 200, `{"total_cents":900}`},
		{"cents=450", 200, `{"total_cents":450}`}, // quantity defaults to 1
		{"cents=450&quantity=0", 422, `"quantity"`},
		{"cents=abc", 422, `"cents"`},
	} {
		resp, err := http.Get(base + "/api/price?" + c.query)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != c.status || !strings.Contains(string(b), c.body) {
			t.Errorf("%s: %d %s", c.query, resp.StatusCode, b)
		}
	}
}

// #endregion http
