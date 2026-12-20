package middleware

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

// Pre-allocated ANSI color codes as byte arrays
var (
	colorReset   = []byte("\033[0m")
	colorRed     = []byte("\033[31m")
	colorGreen   = []byte("\033[32m")
	colorYellow  = []byte("\033[33m")
	colorBlue    = []byte("\033[34m")
	colorMagenta = []byte("\033[35m")
	colorCyan    = []byte("\033[36m")
	spaces       = []byte("                    ") // 20 spaces for padding
)

var rwPool = sync.Pool{
	New: func() any { return &responseWriter{} },
}

var logBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 256)
		return &b
	},
}

// withResponseWriter runs the downstream chain with a pooled responseWriter
// installed, then invokes finish while that wrapper is still installed. This
// lets callers render handler errors through c.Fail (so the wrapper sees the
// real status and body) and observe the final status/byte count. The original
// writer is restored even when the chain panics.
func withResponseWriter(c *zen.Ctx, finish func(rw *responseWriter, handlerErr error)) error {
	rw := rwPool.Get().(*responseWriter)
	rw.ResponseWriter = c.Response
	rw.status = http.StatusOK
	rw.written = 0
	rw.wrote = false
	c.Response = rw

	var (
		handlerErr error
		panicked   bool
		panicVal   any
	)
	// Run in this order: render/log while the wrapper is still installed, then
	// restore and pool it. The cleanup defer runs even if finish panics.
	defer func() {
		c.Response = rw.ResponseWriter
		rw.ResponseWriter = nil
		rwPool.Put(rw)
	}()
	defer func() {
		if panicked {
			if !rw.wrote {
				rw.status = http.StatusInternalServerError
			}
			finish(rw, fmt.Errorf("panic: %v", panicVal))
			return
		}
		// Render the error before restoring the wrapped writer so the engine's
		// response reaches it and the finish callback sees the real status.
		if handlerErr != nil && !rw.wrote {
			_ = c.Fail(handlerErr)
		}

		finish(rw, handlerErr)
	}()

	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
				panicVal = r
			}
		}()
		handlerErr = c.Next()
	}()

	if panicked {
		panic(panicVal)
	}
	return handlerErr
}

// Logger logs HTTP requests with method, path, status code, and response time.
func Logger(c *zen.Ctx) error {
	start := time.Now()

	return withResponseWriter(c, func(rw *responseWriter, _ error) {
		duration := time.Since(start)
		method := c.Request.Method
		path := ""
		if c.Request.URL != nil {
			path = c.Request.URL.EscapedPath()
		}

		bufPtr := logBufPool.Get().(*[]byte)
		buf := (*bufPtr)[:0]

		buf = append(buf, "[ZEN] "...)
		buf = start.AppendFormat(buf, "2006/01/02 15:04:05")
		buf = append(buf, " | "...)
		buf = appendStatusColor(buf, rw.status)
		buf = rightPad(buf, strconv.Itoa(rw.status), 5)
		buf = append(buf, colorReset...)
		buf = append(buf, " | "...)

		buf = rightPad(buf, formatLatency(duration), 9)
		buf = append(buf, " | "...)

		buf = leftPad(buf, c.ClientIP(), 15)
		buf = append(buf, " | "...)
		size := strconv.FormatInt(c.Request.ContentLength, 10) + "->" + strconv.FormatInt(int64(rw.written), 10) + "B"
		buf = rightPad(buf, size, 13)
		buf = append(buf, " | "...)

		buf = appendMethodColor(buf, method)
		buf = leftPad(buf, method, 7)
		buf = append(buf, colorReset...)
		buf = append(buf, " "...)

		buf = append(buf, path...)
		buf = append(buf, '\n')

		_, _ = os.Stdout.Write(buf)

		*bufPtr = buf
		logBufPool.Put(bufPtr)
	})
}

// responseWriter wraps http.ResponseWriter to capture status codes and body sizes.
type responseWriter struct {
	http.ResponseWriter
	status  int
	written int
	wrote   bool
}

var (
	_ http.Flusher  = (*responseWriter)(nil)
	_ http.Hijacker = (*responseWriter)(nil)
	_ http.Pusher   = (*responseWriter)(nil)
	_ io.ReaderFrom = (*responseWriter)(nil)
)

func (rw *responseWriter) WriteHeader(status int) {
	if rw.wrote {
		return
	}
	// Forward informational responses (except 101 Switching Protocols) without
	// finalizing the logged status.
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		rw.ResponseWriter.WriteHeader(status)
		return
	}
	rw.wrote = true
	rw.status = status
	rw.ResponseWriter.WriteHeader(status)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if !rw.wrote {
		rw.WriteHeader(http.StatusOK)
	}
	n, err := rw.ResponseWriter.Write(b)
	rw.written += n
	rw.wrote = true
	return n, err
}

// Unwrap exposes the underlying http.ResponseWriter so that
// http.ResponseController can reach it (SetWriteDeadline, EnableFullDuplex, ...).
func (rw *responseWriter) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

// Flush implements http.Flusher.
func (rw *responseWriter) Flush() {
	// Flush implicitly commits 200 in net/http; do the same here so later
	// WriteHeader calls are ignored and logs show the committed status.
	if !rw.wrote {
		rw.WriteHeader(http.StatusOK)
	}
	if flusher, ok := rw.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Hijack implements http.Hijacker.
func (rw *responseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hijacker, ok := rw.ResponseWriter.(http.Hijacker); ok {
		return hijacker.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

// Push implements http.Pusher.
func (rw *responseWriter) Push(target string, opts *http.PushOptions) error {
	if pusher, ok := rw.ResponseWriter.(http.Pusher); ok {
		return pusher.Push(target, opts)
	}
	return http.ErrNotSupported
}

// ReadFrom implements io.ReaderFrom, forwarding to the underlying writer when
// it supports it and recording the bytes written for the log.
func (rw *responseWriter) ReadFrom(src io.Reader) (int64, error) {
	if !rw.wrote {
		rw.WriteHeader(http.StatusOK)
	}
	if readerFrom, ok := rw.ResponseWriter.(io.ReaderFrom); ok {
		n, err := readerFrom.ReadFrom(src)
		rw.written += int(n)
		rw.wrote = true
		return n, err
	}
	return io.Copy(struct{ io.Writer }{rw}, src)
}

func leftPad(buf []byte, s string, width int) []byte {
	n := width - len(s)
	if n > 0 {
		if n > len(spaces) {
			n = len(spaces)
		}
		buf = append(buf, spaces[:n]...)
	}
	buf = append(buf, s...)
	return buf
}

func rightPad(buf []byte, s string, width int) []byte {
	buf = append(buf, s...)
	n := width - len(s)
	if n > 0 {
		if n > len(spaces) {
			n = len(spaces)
		}
		buf = append(buf, spaces[:n]...)
	}
	return buf
}

func appendStatusColor(buf []byte, status int) []byte {
	switch {
	case status >= 200 && status < 300:
		return append(buf, colorGreen...)
	case status >= 300 && status < 400:
		return append(buf, colorCyan...)
	case status >= 400 && status < 500:
		return append(buf, colorYellow...)
	default:
		return append(buf, colorRed...)
	}
}

func appendMethodColor(buf []byte, method string) []byte {
	switch method {
	case "GET":
		return append(buf, colorBlue...)
	case "POST":
		return append(buf, colorCyan...)
	case "PUT":
		return append(buf, colorYellow...)
	case "DELETE":
		return append(buf, colorRed...)
	default:
		return append(buf, colorMagenta...)
	}
}

func formatLatency(d time.Duration) string {
	switch {
	case d > time.Second:
		return strconv.FormatFloat(float64(d)/float64(time.Second), 'f', 2, 64) + "s"
	case d > time.Millisecond:
		return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 2, 64) + "ms"
	case d > time.Microsecond:
		return strconv.FormatFloat(float64(d)/float64(time.Microsecond), 'f', 1, 64) + "us"
	default:
		return strconv.FormatInt(int64(d), 10) + "ns"
	}
}
