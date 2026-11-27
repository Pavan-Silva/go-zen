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
  -bench='Benchmark(DispatchStatic|DispatchParam|Middleware|JSONResponse|QueryParam|BindJSONValidation|ErrorResponse)/zen' \
  -benchtime=1s -benchmem \
  -cpuprofile=cpu.out -memprofile=mem.out

go tool pprof -top -alloc_space mem.out
```

## Method

- In-process `http.Handler` calls with a no-op `ResponseWriter` and reused requests, so differences reflect framework overhead rather than socket/network cost.
- Every framework sets content type and writes the same body for equivalent cases.
- Gin runs in release mode; Zen uses `Config{DisableBanner: true}`; Echo has no logger/recovery middleware.
- `BindJSONValidation` uses go-playground/validator for all frameworks: Zen binds automatically, Gin binds via `ShouldBindJSON`, Echo calls `Bind` then `Validate`, and stdlib calls `json.Decoder` then `validator.Struct`.
- Results below are medians from `-benchtime=300ms -count=6` on darwin/arm64, Apple M5.

## Results

| Scenario | std | Gin | Echo | Zen | Zen vs best |
|---|---:|---:|---:|---:|---:|
| DispatchStatic | 35.8 ns | 88.3 ns | 100.4 ns | 150.1 ns | 4.19× std |
| DispatchParam | 58.7 ns | 90.5 ns | 113.6 ns | 172.8 ns | 2.94× std |
| Middleware (3 no-ops) | 38.6 ns | 115.7 ns | 106.6 ns | 161.3 ns | 4.18× std |
| JSONResponse | 190.2 ns | 211.2 ns | 221.4 ns | 318.8 ns | 1.68× std |
| QueryParam | 142.7 ns | 196.1 ns | 120.0 ns | 261.8 ns | 2.18× Echo |
| BindJSONNoValidation | 351.4 ns | 416.1 ns | 347.2 ns | 403.3 ns | 1.16× Echo |
| BindJSONValidation | 821.5 ns | 492.7 ns | 819.3 ns | 880.1 ns | 1.79× Gin |
| ErrorResponse | 68.4 ns | 358.6 ns | 508.6 ns | 361.4 ns | ~1× Gin |

Allocations for Zen are also higher in every scenario:

| Scenario | std | Gin | Echo | Zen |
|---|---:|---:|---:|---:|
| DispatchStatic | 0 B / 0 | 48 B / 1 | 16 B / 1 | 466 B / 6 |
| DispatchParam | 16 B / 1 | 48 B / 1 | 32 B / 2 | 482 B / 7 |
| Middleware | 0 B / 0 | 48 B / 1 | 16 B / 1 | 466 B / 6 |
| JSONResponse | 128 B / 4 | 128 B / 4 | 80 B / 3 | 642 B / 11 |
| QueryParam | 416 B / 3 | 464 B / 4 | 16 B / 1 | 882 B / 9 |
| BindJSONNoValidation | 472 B / 5 | 521 B / 6 | 48 B / 2 | 547 B / 8 |
| BindJSONValidation | 601 B / 12 | 553 B / 8 | 171 B / 9 | 677 B / 15 |
| ErrorResponse | 40 B / 2 | 432 B / 8 | 488 B / 10 | 690 B / 13 |

## Findings

1. **Eager request store is the largest dispatch bottleneck.** `Engine.ServeHTTP` installs a `contextStore`, map, `context.WithValue`, and derived request on every request even when no handler calls `Set`/`Get`. This accounts for most of the 466 B / 6 allocs on a trivial route and ~56% of sampled allocation bytes in the memory profile (`net/http.(*Request).WithContext`). It also contradicts the `contextStore` comment claiming lazy allocation.
2. **`QueryParam` reparses the query every call.** `URL.Query()` allocates a fresh `url.Values` map; Echo's raw-query lookup is ~2.2× faster with 1/55th the bytes.
3. **`JSON` has avoidable per-response overhead.** A temp `bufferWriter`, fresh `http.Header`, temp `Ctx`, and content-type header slice are allocated before the pooled buffer is written to the real writer. This is why Zen is ~1.5× Gin/Echo on JSON responses.
4. **Error rendering reuses the full JSON path.** Zen is about equal to Gin but ~5× a hand-written stdlib error response; `NewHTTPError`, `renderError`'s copy, and `Ctx.JSON` all contribute.
5. **Binding itself is not the main Zen problem.** Without validation Zen is within ~15% of the best; with validation, cost is dominated by go-playground/validator. Gin is faster here because its binding stack avoids Zen's context/response allocations, not because Zen validates differently.

The highest-value fixes, in order, are: make the context store lazy, avoid full query parsing for single-key reads, and reduce allocations in the JSON buffer path.
