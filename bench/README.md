# Framework benchmarks

This directory is a standalone benchmark module. Keeping it separate prevents Gin/Echo/validator benchmark dependencies from leaking into the core `go.mod`.

Versions are pinned in `go.mod`:

- Zen: local module (`replace ... => ../`)
- stdlib: `net/http.ServeMux` from Go 1.27
- Gin: `v1.12.0`
- Echo: `v5.4.7` (latest published v5 release; Echo v4 is not included)

## Run

```sh
cd bench
go test -run=^$ -bench=. -benchmem -count=6 | tee bench.txt
benchstat bench.txt
```

Real-world endpoint benchmarks:

```sh
cd bench
go test -run=^$ -bench=BenchmarkRealWorld -benchmem -count=10
```

Profiles:

```sh
cd bench
go test -run=^$ \
  -bench='Benchmark(DispatchStatic|DispatchParam|Middleware|ContextStore|JSONResponse|XMLResponse|QueryParam|BindJSONValidation|ErrorResponse)/zen' \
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
- `RealWorldAPI` composes `POST /api/v1/users/{id}` with tenant context, a request-ID header, an API-key guard, path and query parameters, JSON bind plus validation, and a JSON response. Every framework returns the same body and uses go-playground/validator.
- `RealWorldAPINetwork` serves the same handler through `httptest.Server` with persistent connections and `b.RunParallel`. It includes socket, client, and scheduler costs, so it measures end-to-end throughput rather than framework-only overhead.
- Microbenchmark results below are medians from interleaved base/final runs with `-benchtime=200ms -count=6` on darwin/arm64, Apple M5. Interleaving matters here: sequential A/B runs drifted by ~7% for every framework, including untouched std/Gin/Echo.
- Real-world results below are medians from 20 interleaved rounds of a precompiled binary with `-benchtime=200ms -benchmem`; each round rotates the framework order. A separate 12-round session produced the same ordering. Both ran on darwin/arm64, Apple M5, Go 1.27.4.

## Results

| Scenario | std | Gin | Echo | Zen | Zen vs std |
|---|---:|---:|---:|---:|---:|
| DispatchStatic | 69.1 ns | 87.9 ns | 101.8 ns | 72.2 ns | 1.05× |
| DispatchParam | 87.3 ns | 91.4 ns | 114.7 ns | 96.9 ns | 1.11× |
| Middleware (3 no-ops) | 66.8 ns | 115.7 ns | 106.8 ns | 83.2 ns | 1.25× |
| ContextStore (Set + Get) | 76.4 ns | 168.8 ns | 125.5 ns | 85.6 ns | 1.12× |
| JSONResponse | 188.3 ns | 210.1 ns | 222.8 ns | 202.8 ns | 1.08× |
| JSONResponse (std literal) | 63.6 ns | — | — | — | — |
| XMLResponse | 765.5 ns | 748.2 ns | 769.9 ns | 763.0 ns | 1.00× |
| QueryParam | 172.1 ns | 204.9 ns | 120.6 ns | 109.3 ns | 0.64× |
| BindJSONNoValidation | 382.6 ns | 414.9 ns | 344.3 ns | 326.4 ns | 0.85× |
| BindJSONValidation | 854.9 ns | 488.4 ns | 810.7 ns | 794.1 ns | 0.93× |
| ErrorResponse | 69.2 ns | 361.1 ns | 510.6 ns | 105.8 ns | 1.53× |

Allocations are equal to or better than stdlib for most paths:

| Scenario | std | Gin | Echo | Zen |
|---|---:|---:|---:|---:|
| DispatchStatic | 16 B / 1 | 48 B / 1 | 16 B / 1 | 16 B / 1 |
| DispatchParam | 32 B / 2 | 48 B / 1 | 32 B / 2 | 32 B / 2 |
| Middleware | 16 B / 1 | 48 B / 1 | 16 B / 1 | 16 B / 1 |
| ContextStore | 64 B / 2 | 384 B / 3 | 16 B / 1 | 16 B / 1 |
| JSONResponse | 128 B / 4 | 128 B / 4 | 80 B / 3 | 80 B / 3 |
| JSONResponse (std literal) | 16 B / 1 | — | — | — |
| XMLResponse | 4.531 KiB / 11 | 4.408 KiB / 9 | 4.455 KiB / 10 | 4.411 KiB / 9 |
| QueryParam | 432 B / 4 | 464 B / 4 | 16 B / 1 | 16 B / 1 |
| BindJSONNoValidation | 488 B / 6 | 521 B / 6 | 48 B / 2 | 96 B / 3 |
| BindJSONValidation | 617 B / 13 | 553 B / 8 | 170 B / 9 | 219 B / 10 |
| ErrorResponse | 40 B / 2 | 432 B / 8 | 488 B / 10 | 64 B / 2 |

### Real-world composite API

| Scenario | std | Gin | Echo | Zen |
|---|---:|---:|---:|---:|
| `RealWorldAPI` ns/op | 3.880µ | 2.916µ | 3.236µ | 3.263µ |
| `RealWorldAPI` B/op | 1,722 | 1,552 | 402 | 385 |
| `RealWorldAPI` allocs/op | 24 | 18 | 15 | 14 |

Gin is 10.6% faster than Zen on this composite path (`p=0.000`). Echo and Zen are statistically tied (`p=0.947`). std is 18.9% slower than Zen (`p=0.000`) and allocates 4.5× as much.

### Real-world loopback HTTP

| Scenario | std | Gin | Echo | Zen |
|---|---:|---:|---:|---:|
| `RealWorldAPINetwork` ns/op | 22.70µ | 24.86µ | 21.66µ | 21.48µ |
| `RealWorldAPINetwork` req/s | 44,060 | 40,240 | 46,190 | 46,580 |
| `RealWorldAPINetwork` B/op | 9.462 KiB | 9.407 KiB | 8.033 KiB | 8.050 KiB |
| `RealWorldAPINetwork` allocs/op | 116 | 110 | 107 | 106 |

Zen and Echo are statistically tied here (`p=0.799`). Both beat std by about 5% and Gin by about 14% on throughput (`p<=0.004`); allocation counts differ by at most one between Zen and Echo.

## Findings

1. **The whole pointer context is pooled.** `*Ctx` is acquired from a `sync.Pool` per request and passed through the chain as a pointer, matching Echo/Gin pointer-context semantics. All per-request state lives directly on `Ctx` — response, request, routing match, response flags, four inline value entries, and overflow map — and `releaseCtx` clears active references before reuse. There is no separate `ctxState` allocation.
2. **Dispatch matches stdlib allocations.** A trivial route is `16 B / 1 alloc`, identical to std and Echo and lower than Gin. Request-scoped values are lazy instead of installed through `context.WithValue` on every request.
3. **Small value stores live directly in `Ctx`.** Four inline entries plus a map fallback remove both the separate store allocation and the atomic pointer. In the same interleaved run, `Set` + `Get` went from `127.6 ns / 192 B / 2 allocs` to `85.6 ns / 16 B / 1 alloc` (same allocations as Echo, fewer than std/Gin). The map fallback keeps lookups O(1) past four keys; tests cover overwrite, overflow, `Keys`, `Copy`, and concurrent access.
4. **`QueryParam` no longer parses the whole query.** It reads the requested key directly from `RawQuery`, matching `URL.Query().Get` semantics without building a `url.Values`. Zen is faster than std and slightly faster than Echo. The hand-rolled lookup is fuzzed against `URL.Query()`; unlike `URL.Query`, it is not subject to the 10,000-parameter DoS limit because it never builds a map.
5. **JSON is close to std when both encode a payload.** The `std-literal` row writes a constant body in 63.6 ns because it skips encoding entirely. The fair comparison is `std` using `encoding/json.Marshal`: 188.3 ns / 128 B / 4 allocs versus Zen 202.8 ns / 80 B / 3 allocs. Default serialization writes into a pooled `bytes.Buffer` without a temporary writer/context/header; buffers above 64 KiB are dropped instead of pinned. `WithIndent` alone is sufficient because it implies multiline output. Buffering is also faster than encoding straight to the response writer (137 ns vs 147 ns in an isolated comparison).
6. **The default error path is nearly allocation-free.** Simple `HTTPError` values are quoted with `jsontext.AppendQuote` into a pooled buffer; `errors.AsType` replaces `errors.As`, the body-too-large scan is skipped for explicit errors, and the `HTTPError` copy is gone. Errors are `64 B / 2 allocs`, matching std's allocation count. A hand-rolled escaper and a `//go:noinline` hint were removed after both proved neutral in interleaved benchmarks; fuzzing confirms the fast path still matches the serializer, including invalid UTF-8.
7. **XML uses the same direct-buffer path as JSON.** The default encoder writes into a pooled buffer so encode errors cannot produce a partial response; custom serializers return bytes instead of writing through a scratch context. Zen uses `4.411 KiB / 9 allocs` versus std's `4.531 KiB / 11` and Echo's `4.455 KiB / 10`.
8. **Response writing has one commit path.** `commitResponse` replaces the per-response closure. Custom JSON/XML serializers are pure bytes codecs, so the scratch writer, temporary context, header merge, and pool are gone; an 8-round interleaved A/B measured custom JSON `289.2→234.6 ns` (-18.9%) and custom XML `824.7→761.7 ns` (-7.6%) with unchanged allocations; default JSON/XML/error stayed within drift (≤1.5%). `String` and `HTML` route through `Blob` with a read-only byte view of the string instead of probing `io.StringWriter`; focused 16-round interleaved runs measured `DispatchStatic` 1.35%, `Middleware` 1.87%, and `QueryParam` 1.67% faster than base, with identical allocations.
9. **Binding is no longer a Zen bottleneck.** Without validation Zen is fastest in this suite; with validation it is close to std and Echo. Gin is faster because of its binding/validation stack, not because Zen is doing extra context work.
10. **Template rendering buffers before commit.** `Render` executes into the shared response pool, so a failed `ExecuteTemplate` returns a clean 500 instead of a partial 200. An unpooled Echo-style buffer measured +5%; reusing the shared pool cost `651.0→668.5 ns` (+2.7%) over 20 interleaved rounds with unchanged allocations and a flat std control. Preconfigured templates are supported through `NewTemplates`, and `LoadTemplates` accepts multiple `ParseFS` patterns.
11. **Error and serializer selection share one path.** Error rendering and JSON/XML serializer lookup now use small helpers instead of duplicating predicates. A 12-round interleaved A/B measured error responses `107.8→98.6 ns` (-8.5%) and unvalidated JSON binding `321.4→308.9 ns` (-3.9%) with unchanged allocations; JSON/XML response and std controls stayed within drift.
12. **Gin wins the CPU-heavy composite endpoint.** Its optimized JSON stack makes `RealWorldAPI` about 10% faster than Zen or Echo. Zen and Echo allocate 4× less on the same path, and std's `encoding/json` plus `context.WithValue` is the slowest and most allocating.
13. **Zen and Echo lead end-to-end throughput.** On the loopback HTTP benchmark they are statistically tied, with Zen one allocation per request below Echo. Network and client work compress framework differences: the 5% gain over std and 14% gain over Gin are meaningful but much smaller than the composite in-process gaps.

## Compared with current Echo/Gin/std

Reviewing Echo v5.4.7, Gin v1.12.0, and Go 1.27 internals confirmed several decisions:

- Kept: pointer-native pooled `*Ctx` (matching Echo/Gin whole-context pools), registration-time compiled chains (vs Gin's index/abort), raw single-key query scan (vs Gin/Echo query caches), `ServeMux`/`PathValue` params, streaming `json/v2` binding, buffered default JSON/XML writes, and bytes-returning custom codecs.
- Rejected: unpooled Echo-style template buffering (a focused A/B measured `472.5 ns` vs `449.9 ns`, +5%); the shared pool recovered most of that cost and was kept for clean template errors. Also rejected: Echo's unconditional `QueryUnescape`, Gin's map-only `Keys`, Gin's shared Content-Type slice, Gin's render hierarchy, and a default-only 10,000-query-parameter guard (the `strings.Count` scan would tax every lookup without mirroring `GODEBUG` overrides).
- Rejected `io.WriteString` as a generic fallback: it allocates `[]byte(s)` for writers without `StringWriter`. `String`/`HTML` now use a read-only byte view through `Blob`; this removed the `io.StringWriter` branch and measured 1.35–1.87% faster on text-heavy paths.
- Replaced the custom-serializer scratch pool with bytes-returning codecs. An unpooled scratch prototype measured `291→389 ns / 4→10 allocs` for custom JSON and `842→932 ns / 11→17 allocs` for custom XML; returning bytes was faster (`289→235 ns`, `825→762 ns`) while deleting the scratch. Vendor media types move to `Engine.JSONContentType`/`Engine.XMLContentType` instead of serializer header side effects.
- Rejected replacing the default `MarshalWrite`/`xml.Encoder` paths with `json.Marshal`/`xml.Marshal`: `json/v2.Marshal` clones its encoder buffer, and `xml.Marshal` allocates a fresh `bytes.Buffer`. The existing pooled buffers remain leaner and still guarantee no partial body on encode errors.
- Rejected Echo's representation-header cleanup, `ResponseController`-based SSE flushing, and Gin's no-body status guard here: they are behavior changes rather than response-layer simplifications.
- Added pool hygiene from `encoding/json` and Echo: pooled response buffers larger than 64 KiB are dropped rather than retained indefinitely. This was neutral in interleaved benchmarks (<1 ns).

**Measurement note.** Small differences below ~3% were treated as noise because untouched frameworks moved by the same amount between runs. The context-store and custom-codec changes were the large, repeatable improvements; the `String`/`HTML` change was smaller but repeated across focused interleaved runs. Template buffering was accepted as a deliberate +2.7% trade for clean execution errors, not as a speed win. Other candidate changes were dropped rather than kept on a single favorable run.

The remaining gap to raw `ServeMux` on non-encoding paths is roughly 10–20 ns of `Ctx` setup, with no extra allocations.
