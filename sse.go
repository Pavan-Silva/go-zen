package zen

import (
	"bytes"
	json "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
)

const sseContentType = "text/event-stream; charset=utf-8"

// ErrFlusherUnsupported is returned by SSEvent when the ResponseWriter does not implement http.Flusher.
var ErrFlusherUnsupported = errors.New("sse: SSE requires http.Flusher")

// Pre-allocated static byte slices to completely eliminate runtime string-to-byte allocations.
var (
	prefixEvent   = []byte("event: ")
	prefixData    = []byte("data: ")
	tokenNL       = []byte("\n")
	tokenDoubleNL = []byte("\n\n")
)

// SSEvent writes a Server-Sent Event to the client. It sets default SSE headers
// and flushes the response. Strings and byte slices are written raw with each
// line prefixed by "data: "; other values are encoded with encoding/json/v2 and
// do not use Engine.JSONSerializer.
func (c *Ctx) SSEvent(event string, data any) error {
	// Fast Path: Check if response implements flusher directly
	flusher, ok := c.Response.(http.Flusher)
	if !ok {
		return ErrFlusherUnsupported
	}

	// Serialize error-prone JSON payloads before mutating headers, committing
	// the status, or writing the event prefix, so failures leave the stream
	// untouched.
	var encoded []byte
	switch data.(type) {
	case string, []byte:
	default:
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		encoded = b
	}

	headers := c.Response.Header()
	setDefaultHeader(headers, "Content-Type", sseContentType)
	setDefaultHeader(headers, "Cache-Control", "no-cache")
	setDefaultHeader(headers, "Connection", "keep-alive")
	setDefaultHeader(headers, "X-Accel-Buffering", "no")

	w := c.Response
	c.markCommitted()

	// Write Event Header if present
	if event != "" {
		if _, err := w.Write(prefixEvent); err != nil {
			return err
		}
		if !strings.ContainsAny(event, "\r\n") {
			// Fast path: no CR/LF to strip, so write the string as-is.
			if _, err := io.WriteString(w, event); err != nil {
				return err
			}
		} else {
			// Clean out carriage returns, write once.
			cleaned := make([]byte, 0, len(event))
			for i := 0; i < len(event); i++ {
				if c := event[i]; c != '\r' && c != '\n' {
					cleaned = append(cleaned, c)
				}
			}
			if _, err := w.Write(cleaned); err != nil {
				return err
			}
		}
		if _, err := w.Write(tokenNL); err != nil {
			return err
		}
	}

	// Write Data Payload Block
	if err := writeSSEData(w, data, encoded); err != nil {
		return err
	}

	flusher.Flush()
	return nil
}

// writeSSEData writes one SSE data block. encoded carries the pre-serialized
// JSON payload for non-string, non-byte values.
func writeSSEData(w http.ResponseWriter, data any, encoded []byte) error {
	switch value := data.(type) {
	case string:
		return writeStringSSE(w, value)
	case []byte:
		return writeBytesSSE(w, value)
	default:
		// Standard-library encoding; the configured JSONSerializer is
		// intentionally not used on the SSE hot path.
		if _, err := w.Write(prefixData); err != nil {
			return err
		}
		if _, err := w.Write(encoded); err != nil {
			return err
		}
		_, err := w.Write(tokenDoubleNL)
		return err
	}
}

// writeStringSSE streams a string payload without an unsafe string-to-byte conversion.
func writeStringSSE(w http.ResponseWriter, s string) error {
	if s == "" {
		// Even an empty payload needs a data field or browsers drop the frame.
		if _, err := w.Write(prefixData); err != nil {
			return err
		}
		_, err := w.Write(tokenDoubleNL)
		return err
	}

	for {
		if _, err := w.Write(prefixData); err != nil {
			return err
		}
		idx, skip := nextStringLineEnd(s)
		if idx < 0 {
			_, err := io.WriteString(w, strings.TrimSuffix(s, "\r"))
			if err != nil {
				return err
			}
			_, err = w.Write(tokenDoubleNL)
			return err
		}
		if _, err := io.WriteString(w, s[:idx]); err != nil {
			return err
		}
		if _, err := w.Write(tokenNL); err != nil {
			return err
		}
		s = s[idx+skip:]
	}
}

// nextStringLineEnd returns the index of the next SSE line terminator and the
// number of bytes to skip. A trailing carriage return is stripped as part of
// the final segment instead of producing an empty data field.
func nextStringLineEnd(s string) (int, int) {
	idx := strings.IndexAny(s, "\r\n")
	if idx < 0 {
		return -1, 0
	}
	if s[idx] == '\r' {
		if idx+1 == len(s) {
			return -1, 0
		}
		if s[idx+1] == '\n' {
			return idx, 2
		}
	}
	return idx, 1
}

// writeBytesSSE mirrors writeStringSSE for byte payloads.
func writeBytesSSE(w http.ResponseWriter, b []byte) error {
	if len(b) == 0 {
		// Match the string path: emit a blank data field.
		if _, err := w.Write(prefixData); err != nil {
			return err
		}
		_, err := w.Write(tokenDoubleNL)
		return err
	}

	for {
		if _, err := w.Write(prefixData); err != nil {
			return err
		}
		idx, skip := nextBytesLineEnd(b)
		if idx < 0 {
			if err := cleanWrite(w, b); err != nil {
				return err
			}
			_, err := w.Write(tokenDoubleNL)
			return err
		}
		if err := cleanWrite(w, b[:idx]); err != nil {
			return err
		}
		if _, err := w.Write(tokenNL); err != nil {
			return err
		}
		b = b[idx+skip:]
	}
}

// nextBytesLineEnd is nextStringLineEnd for byte payloads.
func nextBytesLineEnd(b []byte) (int, int) {
	idx := bytes.IndexAny(b, "\r\n")
	if idx < 0 {
		return -1, 0
	}
	if b[idx] == '\r' {
		if idx+1 == len(b) {
			return -1, 0
		}
		if b[idx+1] == '\n' {
			return idx, 2
		}
	}
	return idx, 1
}

// cleanWrite strips out trailing carriage returns ('\r') inline during raw stream flush.
func cleanWrite(w http.ResponseWriter, b []byte) error {
	if len(b) > 0 && b[len(b)-1] == '\r' {
		_, err := w.Write(b[:len(b)-1])
		return err
	}
	_, err := w.Write(b)
	return err
}
