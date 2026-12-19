# The in-memory cache

`cache.Cache` keeps values in memory, so a slow answer (another
company's API, a heavy query) is computed once and reused. It is typed,
expires its entries, bounds its size, and makes one call per key however
many requests ask at once.

## A cache in front of a slow call

<<< @/code/examples/cache/main.go#rates

`cache.New[K, V]` takes the type of the keys and of the values: here, a
currency and its rate. `Get` returns the value of the key; on a miss, it
calls the function, stores what it returns, and returns it.

<<< @/code/examples/cache/main.go#wire

## What the cache guarantees

- **One call per key.** Twenty requests for `USD` at the same moment
  make one call to the supplier; the nineteen others wait for its
  answer.
- **Errors are not kept.** A failed call answers every request that
  waited for it, and the next request asks again.
- **Entries expire.** An entry is dropped `TTL` after it was stored; a
  zero `TTL` keeps it until it is evicted.
- **The size is bounded.** Above `MaxEntries`, the entry used least
  recently goes.
- **A request that gives up does not wait.** Each caller stops waiting
  when its own context ends; the call itself is cancelled once nobody
  waits for it any more.

`Set` stores a value, `Delete` drops a key (after a change you know
about), `Clear` drops everything.

## One cache per instance

The cache lives in the memory of one instance. With several instances,
each has its own, and a change made through one is not seen by the
others before their entry expires. Keep the `TTL` as short as the data
may be out of date: a minute for exchange rates, seconds for a stock
level, never for a permission.

`tenon add --info cache` prints the module's example.

## Full code

::: details main.go
<<< @/code/examples/cache/main.go
:::
