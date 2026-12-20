# Zen

[![Go Reference](https://pkg.go.dev/badge/github.com/Pavan-Silva/go-zen/v2.svg)](https://pkg.go.dev/github.com/Pavan-Silva/go-zen/v2)

A lightweight HTTP framework for Go built on `net/http`. Requires Go 1.27.

## Install

```sh
go get github.com/Pavan-Silva/go-zen/v2
```

## Quickstart

```go
package main

import (
	"log"

	"github.com/Pavan-Silva/go-zen/v2"
)

func main() {
	app := zen.New(":8080")
	app.GET("/hello", func(c *zen.Ctx) error {
		return c.String(200, "Hello, World!")
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
```

## Example API

[`examples/simple-api/main.go`](examples/simple-api/main.go) is a single-file CRUD API with JSON binding and validation, route groups, request IDs, logging, recovery, CORS, security headers, request timeouts, problem-details errors, and graceful shutdown.

```sh
go run ./examples/simple-api
```

## Documentation

Full v2 guide: [zen-docs-steel.vercel.app](https://zen-docs-steel.vercel.app). Migration notes are in [CHANGELOG.md](CHANGELOG.md#v200); only the v2.0.0 section describes the current API.

## License

MIT
