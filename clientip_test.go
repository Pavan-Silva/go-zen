package zen

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// clientIPRequest sends a request through an Engine configured with trusted
// proxies and returns the value observed by Ctx.ClientIP.
func clientIPRequest(t *testing.T, trusted []string, mutate func(*http.Request)) string {
	t.Helper()
	app := New(":0", Config{DisableBanner: true})
	if err := app.SetTrustedProxies(trusted...); err != nil {
		t.Fatalf("SetTrustedProxies(%v) = %v", trusted, err)
	}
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

func TestPeerIP_IgnoresForwardingHeaders(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.5:1234"
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	r.Header.Set("X-Real-IP", "203.0.113.8")

	if got := PeerIP(r); got != "10.0.0.5" {
		t.Fatalf("PeerIP = %q, want peer 10.0.0.5", got)
	}
}

func TestSetTrustedProxies_InvalidLeavesExtractorUnchanged(t *testing.T) {
	app := New(":0", Config{DisableBanner: true})
	if err := app.SetTrustedProxies("10.0.0.0/8"); err != nil {
		t.Fatalf("SetTrustedProxies = %v", err)
	}
	for _, entry := range []string{"", "not-an-ip", "10.0.0.0/33", "300.0.0.0/8"} {
		if err := app.SetTrustedProxies(entry); err == nil {
			t.Errorf("SetTrustedProxies(%q) = nil, want error", entry)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	if got := app.IPExtractor(req); got != "203.0.113.7" {
		t.Fatalf("extractor after invalid updates = %q, want previous 203.0.113.7", got)
	}
}

func TestSetTrustedProxies_NoArgsResetsToDirect(t *testing.T) {
	app := New(":0", Config{DisableBanner: true})
	if err := app.SetTrustedProxies("10.0.0.0/8"); err != nil {
		t.Fatalf("SetTrustedProxies = %v", err)
	}
	if err := app.SetTrustedProxies(); err != nil {
		t.Fatalf("SetTrustedProxies() = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	if got := app.IPExtractor(req); got != "10.0.0.5" {
		t.Fatalf("extractor after reset = %q, want peer 10.0.0.5", got)
	}
}

func TestExtractIPFromXFFHeader(t *testing.T) {
	extractor := ExtractIPFromXFFHeader(TrustIPRange(netip.MustParsePrefix("10.0.0.0/8")))

	t.Run("trusted peer uses chain", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "10.0.0.5:1234"
		req.Header.Set("X-Forwarded-For", "1.1.1.1, 203.0.113.7, 10.0.0.9")
		if got := extractor(req); got != "203.0.113.7" {
			t.Fatalf("extractor = %q, want 203.0.113.7", got)
		}
	})

	t.Run("trusted peer ignores real ip", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "10.0.0.5:1234"
		req.Header.Set("X-Real-IP", "203.0.113.8")
		if got := extractor(req); got != "10.0.0.5" {
			t.Fatalf("extractor = %q, want peer 10.0.0.5", got)
		}
	})

	t.Run("untrusted peer ignores chain", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "198.51.100.7:1234"
		req.Header.Set("X-Forwarded-For", "203.0.113.7")
		if got := extractor(req); got != "198.51.100.7" {
			t.Fatalf("extractor = %q, want peer 198.51.100.7", got)
		}
	})
}

func TestExtractIPFromRealIPHeader(t *testing.T) {
	extractor := ExtractIPFromRealIPHeader(TrustIPRange(netip.MustParsePrefix("10.0.0.0/8")))

	tests := []struct {
		name   string
		remote string
		realIP string
		xff    string
		want   string
	}{
		{name: "trusted peer uses real ip", remote: "10.0.0.5:1234", realIP: "203.0.113.8", want: "203.0.113.8"},
		{name: "trusted peer ignores forwarded for", remote: "10.0.0.5:1234", xff: "203.0.113.7", want: "10.0.0.5"},
		{name: "invalid real ip falls back to peer", remote: "10.0.0.5:1234", realIP: "not-an-ip", want: "10.0.0.5"},
		{name: "untrusted peer ignores real ip", remote: "198.51.100.7:1234", realIP: "203.0.113.8", want: "198.51.100.7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tt.remote
			if tt.realIP != "" {
				req.Header.Set("X-Real-IP", tt.realIP)
			}
			if tt.xff != "" {
				req.Header.Set("X-Forwarded-For", tt.xff)
			}
			if got := extractor(req); got != tt.want {
				t.Fatalf("extractor = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTrustPresets(t *testing.T) {
	tests := []struct {
		name      string
		option    TrustOption
		trusted   []string
		untrusted []string
	}{
		{
			name:      "loopback",
			option:    TrustLoopback(),
			trusted:   []string{"127.0.0.1:1234", "[::1]:1234"},
			untrusted: []string{"10.0.0.5:1234", "[fe80::1]:1234"},
		},
		{
			name:      "link local",
			option:    TrustLinkLocal(),
			trusted:   []string{"169.254.1.1:1234", "[fe80::1]:1234"},
			untrusted: []string{"127.0.0.1:1234", "10.0.0.5:1234"},
		},
		{
			name:      "private net",
			option:    TrustPrivateNet(),
			trusted:   []string{"10.1.2.3:1234", "172.16.5.4:1234", "192.168.1.1:1234", "[fc00::1]:1234"},
			untrusted: []string{"127.0.0.1:1234", "198.51.100.7:1234"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extractor := ExtractIPFromRealIPHeader(tt.option)
			for _, remote := range tt.trusted {
				req := httptest.NewRequest(http.MethodGet, "/", nil)
				req.RemoteAddr = remote
				req.Header.Set("X-Real-IP", "203.0.113.8")
				if got := extractor(req); got != "203.0.113.8" {
					t.Errorf("trusted %s: extractor = %q, want 203.0.113.8", remote, got)
				}
			}
			for _, remote := range tt.untrusted {
				req := httptest.NewRequest(http.MethodGet, "/", nil)
				req.RemoteAddr = remote
				req.Header.Set("X-Real-IP", "203.0.113.8")
				host, _ := peerAddr(req)
				if got := extractor(req); got != host {
					t.Errorf("untrusted %s: extractor = %q, want peer %s", remote, got, host)
				}
			}
		})
	}
}

func TestEngineIPExtractorCustom(t *testing.T) {
	app := New(":0", Config{DisableBanner: true})
	app.IPExtractor = func(r *http.Request) string {
		return "custom:" + r.Header.Get("X-Client")
	}
	var got string
	app.GET("/ip", func(c *Ctx) error {
		got = c.ClientIP()
		return nil
	})

	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.Header.Set("X-Client", "abc")
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	app.ServeHTTP(httptest.NewRecorder(), req)

	if got != "custom:abc" {
		t.Fatalf("ClientIP = %q, want custom:abc", got)
	}
}

func TestClientIP_IgnoresXForwardedForByDefault(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")
	r.RemoteAddr = "127.0.0.1:12345"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "127.0.0.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "127.0.0.1")
	}
}

func TestClientIP_IgnoresXRealIPByDefault(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Real-IP", "10.0.0.1")
	r.RemoteAddr = "127.0.0.1:12345"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "127.0.0.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "127.0.0.1")
	}
}

func TestClientIP_RemoteAddr(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "192.168.1.1:54321"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "192.168.1.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "192.168.1.1")
	}
}

func TestClientIP_RemoteAddrNoPort(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.1"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "10.0.0.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "10.0.0.1")
	}
}

func TestClientIP_NilContext(t *testing.T) {
	var c *Ctx
	if got := c.ClientIP(); got != "" {
		t.Fatalf("nil Ctx.ClientIP = %q, want empty", got)
	}
	if got := (&Ctx{}).ClientIP(); got != "" {
		t.Fatalf("Ctx.ClientIP with nil Request = %q, want empty", got)
	}
}

func TestPeerIP_NilRequest(t *testing.T) {
	if got := PeerIP(nil); got != "" {
		t.Fatalf("PeerIP(nil) = %q, want empty", got)
	}
}
