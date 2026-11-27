package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

// SlogLogger logs one structured record per request. With no argument it uses
// slog.Default(); 5xx responses and handler errors are logged at error level.
func SlogLogger(logger ...*slog.Logger) zen.HandlerFunc {
	var log *slog.Logger
	if len(logger) > 0 && logger[0] != nil {
		log = logger[0]
	} else {
		log = slog.Default()
	}

	return func(c zen.Ctx) error {
		start := time.Now()

		rw := rwPool.Get().(*responseWriter)
		rw.ResponseWriter = c.Response
		rw.status = http.StatusOK
		rw.written = 0
		rw.wrote = false
		c.Response = rw

		var handlerErr error
		defer func() {
			// Render the error before restoring the wrapped writer so the
			// logged status and byte count reflect the real error response.
			if handlerErr != nil && !rw.wrote {
				_ = c.Fail(handlerErr)
			}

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

			c.Response = rw.ResponseWriter
			rw.ResponseWriter = nil
			rwPool.Put(rw)
		}()

		handlerErr = c.Next()
		return handlerErr
	}
}
