# Framework benchmarks

This directory is a standalone benchmark module. Keeping it separate prevents Gin/Echo/validator benchmark dependencies from leaking into the core `go.mod`.

Versions are pinned in `go.mod`:

- Zen: local module (`replace ... => ../`)
- stdlib: `net/http.ServeMux` from Go 1.27
- Gin: `v1.12.0`
- Echo: `v5.4.7` (current v5 line; Echo v4 is not included)

## Run

```sh
cd bench
go test -run=^$ -bench=. -benchmem -count=6 | tee bench.txt
benchstat bench.txt
```

Profiles:

```sh
cd bench
go test -run=^$ \
  -bench='Benchmark(DispatchStatic|DispatchParam|Middleware|ContextStore|JSONResponse|QueryParam|BindJSONValidation|ErrorResponse)/zen' \
  -benchtime=1s -benchmem \
  -cpuprofile=cpu.out -memprofile=mem.out

go tool pprof -top -alloc_space mem.out
```

## Method

- In-process `http.Handler` calls with a no-op `ResponseWriter` and reused requests, so differences reflect framework overhead rather than socket/network cost.
- Every framework sets the same content type and writes the same body for equivalent cases.
- `JSONResponse/std-literal` writes a constant JSON body; it is deliberately not equivalent to encoding a payload and only isolates raw `ServeMux` overhead.
- Gin runs in release mode; Zen uses `Config{DisableBanner: true}`; Echo has no logger/recovery middleware.
- `BindJSONValidation` uses go-playground/validator for all frameworks: Zen binds automatically, Gin binds via `ShouldBindJSON`, Echo calls `Bind` then `Validate`, and stdlib calls `json.Decoder` then `validator.Struct`.
- Results below are medians from `-benchtime=300ms -count=6` on darwin/arm64, Apple M5.

## Results

| Scenario | std | Gin | Echo | Zen | Zen vs std |
|---|---:|---:|---:|---:|---:|
| DispatchStatic | 63.7 ns | 89.7 ns | 100.2 ns | 74.0 ns | 1.16× |
| DispatchParam | 87.7 ns | 93.9 ns | 112.6 ns | 98.6 ns | 1.12× |
| Middleware (3 no-ops) | 67.3 ns | 115.9 ns | 106.0 ns | 84.1 ns | 1.25× |
| ContextStore (Set + Get) | 78.1 ns | 173.7 ns | 123.9 ns | 118.0 ns | 1.51× |
| JSONResponse | 189.1 ns | 210.0 ns | 221.8 ns | 204.3 ns | 1.08× |
| JSONResponse (std literal) | 62.9 ns | — | — | — | — |
| QueryParam | 171.5 ns | 202.2 ns | 118.8 ns | 110.8 ns | 0.65× |
| BindJSONNoValidation | 380.9 ns | 415.4 ns | 348.0 ns | 329.9 ns | 0.87× |
| BindJSONValidation | 865.4 ns | 495.1 ns | 818.6 ns | 814.2 ns | 0.94× |
| ErrorResponse | 71.2 ns | 356.1 ns | 512.5 ns | 106.8 ns | 1.50× |

Allocations are now equal to or better than stdlib for most paths:

| Scenario | std | Gin | Echo | Zen |
|---|---:|---:|---:|---:|
| DispatchStatic | 16 B / 1 | 48 B / 1 | 16 B / 1 | 16 B / 1 |
| DispatchParam | 32 B / 2 | 48 B / 1 | 32 B / 2 | 32 B / 2 |
| Middleware | 16 B / 1 | 48 B / 1 | 16 B / 1 | 16 B / 1 |
| ContextStore | 64 B / 2 | 384 B / 3 | 16 B / 1 | 192 B / 2 |
| JSONResponse | 128 B / 4 | 128 B / 4 | 80 B / 3 | 80 B / 3 |
| JSONResponse (std literal) | 16 B / 1 | — | — | — |
| QueryParam | 432 B / 4 | 464 B / 4 | 16 B / 1 | 16 B / 1 |
| BindJSONNoValidation | 488 B / 6 | 521 B / 6 | 48 B / 2 | 96 B / 3 |
| BindJSONValidation | 617 B / 13 | 553 B / 8 | 170 B / 9 | 219 B / 10 |
| ErrorResponse | 40 B / 2 | 432 B / 8 | 488 B / 10 | 64 B / 2 |

## Findings

1. **Only the shared state is pooled, not the whole context.** `Ctx` is a small value handle passed through the chain; a full `Ctx` pool would add `Get`/`Put` work and require clearing `Response`, `Request`, and `next` without removing an allocation on the normal path. The pooled `ctxState` is the only per-request object that would otherwise be heap-allocated.
2. **Dispatch matches stdlib allocations.** The request value store is lazy and lives in the pooled `ctxState` instead of being installed through `context.WithValue` on every request. A trivial route is `16 B / 1 alloc`, identical to std and Echo and lower than Gin.
3. **Small value stores stay inline.** A map-per-request costs three allocations on the first `Set`; keeping four entries directly in `contextStore` brings `Set` + `Get` to one allocation and 36 ns in the isolated comparison, and the HTTP scenario to `192 B / 2 allocs` (down from `384 B / 4`). The map fallback keeps lookups O(1) once a request sets more than four keys. Fuzz tests cover both paths.
4. **`QueryParam` no longer parses the whole query.** It reads the requested key directly from `RawQuery`, matching `URL.Query().Get` semantics without building a `url.Values`. Zen is now faster than std and comparable to Echo. The hand-rolled lookup is fuzzed against `URL.Query()`; unlike `URL.Query`, it is not subject to the 10,000-parameter DoS limit because it never builds a map.
5. **JSON is close to std when both encode a payload.** The `std-literal` row writes a constant body in 63.2 ns because it skips encoding entirely. The fair comparison is `std` using `encoding/json.Marshal`: 189.1 ns / 128 B / 4 allocs versus Zen 204.3 ns / 80 B / 3 allocs. Default serialization writes into a pooled `bytes.Buffer` without a temporary writer/context/header, so the remaining gap is `encoding/json/v2` reflection plus the small framework dispatch cost. Buffering is also faster than encoding straight to the response writer (137 ns vs 147 ns in an isolated comparison).
6. **The default error path is nearly allocation-free.** Simple `HTTPError` values are quoted with `jsontext.AppendQuote` into a pooled buffer; `errors.AsType` replaces `errors.As`, the body-too-large scan is skipped for explicit errors, and the `HTTPError` copy is gone. Errors are `64 B / 2 allocs`, matching std's allocation count. A hand-rolled escaper and a `//go:noinline` hint were removed after both proved neutral in interleaved benchmarks; fuzzing confirms the fast path still matches the serializer, including invalid UTF-8.
7. **Binding is no longer a Zen bottleneck.** Without validation Zen is fastest in this suite; with validation it is close to std and Echo. Gin is faster because of its binding/validation stack, not because Zen is doing extra context work.

**Measurement note.** Sequential A/B runs drifted by about 7% for every framework, including untouched std and Gin, so the optimizations above were validated with interleaved runs across worktrees and with in-process comparisons of the two implementations. Changes that stayed within that noise (`//go:noinline`, the hand-rolled JSON escaper) were dropped rather than kept.

The remaining gap to raw `ServeMux` on non-encoding paths is roughly 10–20 ns of `Ctx`/state setup, with no extra allocations.
