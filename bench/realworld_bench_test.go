package bench

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func runHTTPStatus(b *testing.B, h http.Handler, req *http.Request, before func(), wantStatus int) {
	b.Helper()
	w := newBenchWriter()

	for b.Loop() {
		w.reset()
		if before != nil {
			before()
		}
		h.ServeHTTP(w, req)
	}

	if w.status != wantStatus {
		b.Fatalf("status = %d, want %d", w.status, wantStatus)
	}
}

func newRealWorldRequest() (*http.Request, *resetBody) {
	req, body := newJSONRequest(http.MethodPost, realWorldPath, validBody)
	req.Header.Set(tenantHeader, "acme")
	req.Header.Set(apiKeyHeader, "secret")
	return req, body
}

func BenchmarkRealWorldAPI(b *testing.B) {
	for _, tc := range realWorldHandlers {
		b.Run(tc.name, func(b *testing.B) {
			req, body := newRealWorldRequest()
			runHTTPStatus(b, tc.newHandler(), req, func() { body.reset(validBody) }, http.StatusOK)
		})
	}
}

func BenchmarkRealWorldAPINetwork(b *testing.B) {
	const maxIdleConns = 64

	for _, tc := range realWorldHandlers {
		b.Run(tc.name, func(b *testing.B) {
			server := httptest.NewUnstartedServer(tc.newHandler())
			server.Start()

			client := &http.Client{
				Transport: &http.Transport{
					MaxIdleConns:        maxIdleConns,
					MaxIdleConnsPerHost: maxIdleConns,
					IdleConnTimeout:     90 * time.Second,
				},
			}
			b.Cleanup(func() {
				client.CloseIdleConnections()
				server.Close()
			})

			body := []byte(validBody)
			target := server.URL + realWorldPath
			start := time.Now()

			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
					if err != nil {
						b.Errorf("create request: %v", err)
						return
					}
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set(tenantHeader, "acme")
					req.Header.Set(apiKeyHeader, "secret")

					resp, err := client.Do(req)
					if err != nil {
						b.Errorf("send request: %v", err)
						return
					}
					_, copyErr := io.Copy(io.Discard, resp.Body)
					closeErr := resp.Body.Close()
					if copyErr != nil || closeErr != nil {
						b.Errorf("read response: copy=%v close=%v", copyErr, closeErr)
						return
					}
					if resp.StatusCode != http.StatusOK {
						b.Errorf("status = %d, want 200", resp.StatusCode)
						return
					}
				}
			})

			b.ReportMetric(float64(b.N)/time.Since(start).Seconds(), "req/s")
		})
	}
}
