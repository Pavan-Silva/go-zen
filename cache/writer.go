package cache

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
)

type cacheWriter struct {
	http.ResponseWriter
	header      http.Header
	status      int
	body        bytes.Buffer
	wroteHeader bool
	streamed    bool
	hijacked    bool
}

var (
	_ http.Flusher  = (*cacheWriter)(nil)
	_ http.Hijacker = (*cacheWriter)(nil)
	_ http.Pusher   = (*cacheWriter)(nil)
)

func (w *cacheWriter) Header() http.Header {
	return w.header
}

func (w *cacheWriter) WriteHeader(statusCode int) {
	if w.wroteHeader || w.hijacked || w.streamed {
		return
	}
	w.status = statusCode
	w.wroteHeader = true
}

func (w *cacheWriter) Write(p []byte) (int, error) {
	if w.hijacked || w.streamed {
		return w.ResponseWriter.Write(p)
	}
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.body.Write(p)
}

func (w *cacheWriter) Flush() {
	if w.hijacked {
		if f, ok := w.ResponseWriter.(http.Flusher); ok {
			f.Flush()
		}
		return
	}
	if !w.streamed {
		w.streamed = true
		if !w.wroteHeader {
			w.status = http.StatusOK
			w.wroteHeader = true
		}
		copyHeader(w.ResponseWriter.Header(), w.header)
		w.ResponseWriter.WriteHeader(w.status)
		if w.body.Len() > 0 {
			_, _ = w.ResponseWriter.Write(w.body.Bytes())
			w.body.Reset()
		}
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *cacheWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	conn, rw, err := h.Hijack()
	if err == nil {
		w.hijacked = true
	}
	return conn, rw, err
}

func (w *cacheWriter) Push(target string, opts *http.PushOptions) error {
	p, ok := w.ResponseWriter.(http.Pusher)
	if !ok {
		return http.ErrNotSupported
	}
	return p.Push(target, opts)
}

func (w *cacheWriter) statusCode() int {
	if !w.wroteHeader {
		return http.StatusOK
	}
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}
