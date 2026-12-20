package zen

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// IPExtractor resolves the client IP from a request. It must be safe for
// concurrent use. Configure Engine.IPExtractor before serving requests; a nil
// extractor uses the direct peer address from RemoteAddr.
type IPExtractor func(*http.Request) string

// PeerIP returns the host portion of r.RemoteAddr, taking the host part when
// net.SplitHostPort succeeds. It never reads forwarding headers such as
// X-Forwarded-For or X-Real-IP; use Ctx.ClientIP with a configured
// Engine.IPExtractor (for example via Engine.SetTrustedProxies) when the
// request arrives through a reverse proxy.
func PeerIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	host, addr := peerAddr(r)
	return ipString(host, addr)
}

// ClientIP returns the client IP resolved through the engine's configured
// IPExtractor, or the direct peer address from RemoteAddr when none is set.
// Forwarding headers are only honored when the extractor allows them, for
// example after Engine.SetTrustedProxies.
func (c *Ctx) ClientIP() string {
	if c == nil || c.Request == nil {
		return ""
	}
	if c.engine != nil && c.engine.IPExtractor != nil {
		return c.engine.IPExtractor(c.Request)
	}
	return PeerIP(c.Request)
}

// peerAddr returns the host portion of r.RemoteAddr and its parsed,
// IPv4-unmapped address. addr is invalid when the host is not an IP address.
func peerAddr(r *http.Request) (host string, addr netip.Addr) {
	host = r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	parsed, err := netip.ParseAddr(host)
	if err != nil {
		return host, netip.Addr{}
	}
	return host, parsed.Unmap()
}

func ipString(host string, addr netip.Addr) string {
	if addr.IsValid() {
		return addr.String()
	}
	return host
}

// ExtractIPDirect returns an IPExtractor that uses the direct peer address
// from RemoteAddr and ignores all forwarding headers.
func ExtractIPDirect() IPExtractor {
	return func(r *http.Request) string {
		return PeerIP(r)
	}
}

// TrustOption adds proxy address ranges trusted by a forwarding-header
// extractor. Pass options to ExtractIPFromXFFHeader or
// ExtractIPFromRealIPHeader.
type TrustOption func(*trustConfig)

type trustConfig struct {
	prefixes []netip.Prefix
}

func trustPrefixes(prefixes ...netip.Prefix) TrustOption {
	return func(c *trustConfig) {
		for _, prefix := range prefixes {
			c.prefixes = append(c.prefixes, normalizePrefix(prefix))
		}
	}
}

// TrustIPRange trusts peers within prefix.
func TrustIPRange(prefix netip.Prefix) TrustOption {
	return func(c *trustConfig) {
		if !prefix.IsValid() {
			panic("zen: TrustIPRange requires a valid prefix")
		}
		c.prefixes = append(c.prefixes, normalizePrefix(prefix))
	}
}

// TrustLoopback trusts loopback peers in both IPv4 and IPv6.
func TrustLoopback() TrustOption {
	return trustPrefixes(
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("::1/128"),
	)
}

// TrustLinkLocal trusts link-local peers in both IPv4 and IPv6.
func TrustLinkLocal() TrustOption {
	return trustPrefixes(
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("fe80::/10"),
	)
}

// TrustPrivateNet trusts private-network peers: RFC 1918 IPv4 ranges and
// IPv6 unique local addresses.
func TrustPrivateNet() TrustOption {
	return trustPrefixes(
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("fc00::/7"),
	)
}

func normalizePrefix(prefix netip.Prefix) netip.Prefix {
	if addr := prefix.Addr(); addr.Is4In6() && prefix.Bits() >= 96 {
		prefix = netip.PrefixFrom(addr.Unmap(), prefix.Bits()-96)
	}
	return prefix.Masked()
}

func trustedPrefixes(options []TrustOption) []netip.Prefix {
	var cfg trustConfig
	for _, option := range options {
		if option != nil {
			option(&cfg)
		}
	}
	return cfg.prefixes
}

// ExtractIPFromXFFHeader returns an extractor that reads X-Forwarded-For only
// when the direct peer is inside one of the trusted ranges given by options.
// The chain is walked right-to-left, skipping trusted hops; the first
// untrusted address is returned, so entries appended by clients cannot spoof
// the result. It falls back to the direct peer when the peer is not trusted or
// no valid forwarded address is present.
func ExtractIPFromXFFHeader(options ...TrustOption) IPExtractor {
	prefixes := trustedPrefixes(options)
	return func(r *http.Request) string {
		if r == nil {
			return ""
		}
		host, peer := peerAddr(r)
		if !peer.IsValid() || !addrInPrefixes(peer, prefixes) {
			return ipString(host, peer)
		}
		if ip, ok := forwardedClientIP(r, prefixes); ok {
			return ip
		}
		return ipString(host, peer)
	}
}

// ExtractIPFromRealIPHeader returns an extractor that reads X-Real-IP only
// when the direct peer is inside one of the trusted ranges given by options.
// Invalid or missing values fall back to the direct peer.
func ExtractIPFromRealIPHeader(options ...TrustOption) IPExtractor {
	prefixes := trustedPrefixes(options)
	return func(r *http.Request) string {
		if r == nil {
			return ""
		}
		host, peer := peerAddr(r)
		if peer.IsValid() && addrInPrefixes(peer, prefixes) {
			if ip, ok := headerIP(r, "X-Real-IP"); ok {
				return ip
			}
		}
		return ipString(host, peer)
	}
}

// trustedProxyExtractor combines X-Forwarded-For with an X-Real-IP fallback.
func trustedProxyExtractor(prefixes []netip.Prefix) IPExtractor {
	return func(r *http.Request) string {
		if r == nil {
			return ""
		}
		host, peer := peerAddr(r)
		if !peer.IsValid() || !addrInPrefixes(peer, prefixes) {
			return ipString(host, peer)
		}
		if ip, ok := forwardedClientIP(r, prefixes); ok {
			return ip
		}
		if ip, ok := headerIP(r, "X-Real-IP"); ok {
			return ip
		}
		return ipString(host, peer)
	}
}

func headerIP(r *http.Request, name string) (string, bool) {
	value := strings.TrimSpace(r.Header.Get(name))
	if value == "" {
		return "", false
	}
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return "", false
	}
	return addr.Unmap().String(), true
}

func forwardedClientIP(r *http.Request, trusted []netip.Prefix) (string, bool) {
	values := r.Header.Values("X-Forwarded-For")
	if len(values) == 0 {
		return "", false
	}

	var entries []string
	for _, value := range values {
		for part := range strings.SplitSeq(value, ",") {
			if entry := strings.TrimSpace(part); entry != "" {
				entries = append(entries, entry)
			}
		}
	}
	if len(entries) == 0 {
		return "", false
	}

	leftmost := ""
	for i := len(entries) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(entries[i])
		if err != nil {
			return "", false
		}
		addr = addr.Unmap()
		leftmost = addr.String()
		if !addrInPrefixes(addr, trusted) {
			return leftmost, true
		}
	}
	// Every hop is a trusted proxy, so the leftmost entry is the origin.
	return leftmost, true
}

func addrInPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	if !addr.IsValid() || len(prefixes) == 0 {
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// parseTrustedProxies parses IP addresses and CIDR prefixes for
// SetTrustedProxies. Invalid or empty entries return an error.
func parseTrustedProxies(entries []string) ([]netip.Prefix, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			return nil, fmt.Errorf("zen: trusted proxy entry must not be empty")
		}
		if strings.Contains(entry, "/") {
			prefix, err := netip.ParsePrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("zen: invalid trusted proxy %q: %w", entry, err)
			}
			prefixes = append(prefixes, normalizePrefix(prefix))
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("zen: invalid trusted proxy %q: %w", entry, err)
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}

// SetTrustedProxies configures Engine.IPExtractor to resolve the client IP
// from X-Forwarded-For (walked right-to-left past trusted hops) with an
// X-Real-IP fallback. Forwarding headers are honored only when the direct peer
// matches one of proxies; each entry is an IP address or CIDR range. With no
// entries, forwarding headers are ignored. Call before serving requests.
// Invalid entries return an error and leave the extractor unchanged.
func (e *Engine) SetTrustedProxies(proxies ...string) error {
	prefixes, err := parseTrustedProxies(proxies)
	if err != nil {
		return err
	}
	if len(prefixes) == 0 {
		e.IPExtractor = ExtractIPDirect()
		return nil
	}
	e.IPExtractor = trustedProxyExtractor(prefixes)
	return nil
}
