package cache

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
)

type cacheWriter struct {
	http.ResponseWriter
	header      http.Header
	status      int
	body        bytes.Buffer
	maxBody     int64
	wroteHeader bool
	headerSent  bool
	streamed    bool
	hijacked    bool
	tooLarge    bool
}

var (
	_ http.Flusher  = (*cacheWriter)(nil)
	_ http.Hijacker = (*cacheWriter)(nil)
	_ http.Pusher   = (*cacheWriter)(nil)
	_ io.ReaderFrom = (*cacheWriter)(nil)
)

func (w *cacheWriter) Header() http.Header {
	return w.header
}

func (w *cacheWriter) WriteHeader(statusCode int) {
	if w.wroteHeader || w.hijacked || w.streamed {
		return
	}
	// Forward informational responses (except 101 Switching Protocols) to the
	// underlying writer without committing the final status.
	if statusCode >= 100 && statusCode < 200 && statusCode != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(statusCode)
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
	if w.tooLarge {
		return w.ResponseWriter.Write(p)
	}
	if w.maxBody > 0 && int64(w.body.Len()+len(p)) > w.maxBody {
		// Body exceeds cache limit: flush buffered bytes and switch to pass-through.
		w.tooLarge = true
		w.streamed = true
		// If handler set an explicit Content-Length for the full body, it's no
		// longer safe to promise once we switch modes mid-stream.
		w.header.Del("Content-Length")
		if err := w.flushToClient(); err != nil {
			return 0, err
		}
		return w.ResponseWriter.Write(p)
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
		_ = w.flushToClient()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *cacheWriter) flushToClient() error {
	if w.headerSent {
		if w.body.Len() > 0 {
			_, err := w.ResponseWriter.Write(w.body.Bytes())
			w.body.Reset()
			return err
		}
		return nil
	}
	copyHeader(w.ResponseWriter.Header(), w.header)
	w.ResponseWriter.WriteHeader(w.statusCode())
	w.headerSent = true
	if w.body.Len() > 0 {
		_, err := w.ResponseWriter.Write(w.body.Bytes())
		w.body.Reset()
		return err
	}
	return nil
}

// Unwrap exposes the underlying writer to http.ResponseController.
func (w *cacheWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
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

// ReadFrom implements io.ReaderFrom by writing through cacheWriter so the body
// stays buffered and subject to the cache body limit instead of bypassing it.
func (w *cacheWriter) ReadFrom(src io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{w}, src)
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
