package zen

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// clientIPRequest sends a request through an Engine configured with trusted
// proxies and returns the value observed by Ctx.ClientIP.
func clientIPRequest(t *testing.T, trusted []string, mutate func(*http.Request)) string {
	t.Helper()
	app := New(":0", Config{DisableBanner: true, TrustedProxies: trusted})
	var got string
	app.GET("/ip", func(c *Ctx) error {
		got = c.ClientIP()
		return nil
	})
	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	mutate(req)
	app.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientIP_TrustedProxy(t *testing.T) {
	trusted := []string{"10.0.0.0/8", "192.0.2.10", "2001:db8::/32"}

	tests := []struct {
		name    string
		remote  string
		headers map[string][]string
		want    string
	}{
		{
			name:    "forwarded for from trusted peer",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Forwarded-For": {"203.0.113.7"}},
			want:    "203.0.113.7",
		},
		{
			name:    "forwarded chain skips trusted hops",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Forwarded-For": {"203.0.113.7, 10.0.0.9"}},
			want:    "203.0.113.7",
		},
		{
			name:    "client-appended left entries ignored",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Forwarded-For": {"1.1.1.1, 203.0.113.7, 10.0.0.9"}},
			want:    "203.0.113.7",
		},
		{
			name:    "all trusted hops use leftmost",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Forwarded-For": {"10.0.0.1, 10.0.0.2"}},
			want:    "10.0.0.1",
		},
		{
			name:    "untrusted peer ignores forwarding headers",
			remote:  "198.51.100.7:1234",
			headers: map[string][]string{"X-Forwarded-For": {"203.0.113.7"}, "X-Real-IP": {"203.0.113.8"}},
			want:    "198.51.100.7",
		},
		{
			name:    "trusted peer uses real ip without forwarded for",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Real-IP": {"203.0.113.8"}},
			want:    "203.0.113.8",
		},
		{
			name:    "invalid forwarded for falls back to real ip",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Forwarded-For": {"not-an-ip"}, "X-Real-IP": {"203.0.113.8"}},
			want:    "203.0.113.8",
		},
		{
			name:    "invalid forwarded for falls back to peer",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Forwarded-For": {"not-an-ip"}},
			want:    "10.0.0.5",
		},
		{
			name:    "trusted bare ip config",
			remote:  "192.0.2.10:9999",
			headers: map[string][]string{"X-Forwarded-For": {"203.0.113.11"}},
			want:    "203.0.113.11",
		},
		{
			name:    "trusted ipv6 peer",
			remote:  "[2001:db8::1]:443",
			headers: map[string][]string{"X-Forwarded-For": {"203.0.113.12"}},
			want:    "203.0.113.12",
		},
		{
			name:    "multiple forwarded header lines",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Forwarded-For": {"203.0.113.7, 10.0.0.9", "10.0.0.10"}},
			want:    "203.0.113.7",
		},
		{
			name:    "empty values ignored",
			remote:  "10.0.0.5:1234",
			headers: map[string][]string{"X-Forwarded-For": {" , ", ""}},
			want:    "10.0.0.5",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := clientIPRequest(t, trusted, func(r *http.Request) {
				r.RemoteAddr = tt.remote
				for key, values := range tt.headers {
					for _, value := range values {
						r.Header.Add(key, value)
					}
				}
			})
			if got != tt.want {
				t.Fatalf("ClientIP = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestClientIP_PackageFunctionIgnoresForwardingHeaders(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.5:1234"
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	r.Header.Set("X-Real-IP", "203.0.113.8")

	if got := ClientIP(r); got != "10.0.0.5" {
		t.Fatalf("ClientIP = %q, want peer 10.0.0.5", got)
	}
}

func TestClientIP_InvalidTrustedProxiesPanic(t *testing.T) {
	for _, entry := range []string{"", "not-an-ip", "10.0.0.0/33", "300.0.0.0/8"} {
		t.Run("entry_"+entry, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatalf("New with TrustedProxies %q did not panic", entry)
				}
			}()
			New(":0", Config{TrustedProxies: []string{entry}})
		})
	}
}
