package middleware

import (
	"log/slog"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

// SlogLogger logs one structured record per request. With no argument it uses
// slog.Default(); at most one custom logger may be passed. More than one is a
// misconfiguration and panics. 5xx responses and handler errors are logged at
// error level.
func SlogLogger(logger ...*slog.Logger) zen.HandlerFunc {
	if len(logger) > 1 {
		panic("middleware: SlogLogger accepts at most one logger")
	}

	var log *slog.Logger
	if len(logger) > 0 && logger[0] != nil {
		log = logger[0]
	} else {
		log = slog.Default()
	}

	return func(c *zen.Ctx) error {
		start := time.Now()

		return withResponseWriter(c, func(rw *responseWriter, handlerErr error) {
			attrs := make([]slog.Attr, 0, 8)
			attrs = append(attrs,
				slog.String("method", c.Request.Method),
				slog.String("path", c.Request.URL.Path),
				slog.Int("status", rw.status),
				slog.Duration("duration", time.Since(start)),
				slog.String("ip", c.ClientIP()),
				slog.Int("bytes", rw.written),
			)
			if id := GetRequestID(c); id != "" {
				attrs = append(attrs, slog.String("request_id", id))
			}

			level := slog.LevelInfo
			if rw.status >= 500 || handlerErr != nil {
				level = slog.LevelError
				if handlerErr != nil {
					attrs = append(attrs, slog.String("error", handlerErr.Error()))
				}
			}
			log.LogAttrs(c.Request.Context(), level, "http request", attrs...)
		})
	}
}
