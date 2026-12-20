package zen

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP returns the host portion of r.RemoteAddr, taking the host part when
// net.SplitHostPort succeeds. It never reads forwarding headers such as
// X-Forwarded-For or X-Real-IP; use Ctx.ClientIP on an Engine configured with
// Config.TrustedProxies when the request arrives through a reverse proxy.
func ClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	host, addr := peerAddr(r)
	return ipString(host, addr)
}

// ClientIP returns the client IP address. Forwarding headers (X-Forwarded-For,
// X-Real-IP) are honored only when the direct peer is covered by
// Config.TrustedProxies; otherwise the peer address from RemoteAddr is used.
func (c *Ctx) ClientIP() string {
	if c == nil || c.Request == nil {
		return ""
	}
	if c.engine == nil {
		return ClientIP(c.Request)
	}
	return clientIPFrom(c.Request, c.engine.trustedProxies)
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

// clientIPFrom resolves the client IP for r, trusting forwarding headers only
// when the direct peer is within trusted. The X-Forwarded-For chain is walked
// right-to-left; trusted hops are skipped and the first untrusted address is
// the client, so entries appended by clients cannot spoof the result.
func clientIPFrom(r *http.Request, trusted []netip.Prefix) string {
	if r == nil {
		return ""
	}
	host, peer := peerAddr(r)
	if !peer.IsValid() || !addrInPrefixes(peer, trusted) {
		return ipString(host, peer)
	}
	if ip, ok := forwardedClientIP(r, trusted); ok {
		return ip
	}
	if real := strings.TrimSpace(r.Header.Get("X-Real-IP")); real != "" {
		if addr, err := netip.ParseAddr(real); err == nil {
			return addr.Unmap().String()
		}
	}
	return ipString(host, peer)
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

// parseTrustedProxies parses IP addresses and CIDR prefixes from Config.
// Invalid or empty entries are a startup misconfiguration and panic.
func parseTrustedProxies(entries []string) []netip.Prefix {
	if len(entries) == 0 {
		return nil
	}
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			panic("zen: TrustedProxies entries must not be empty")
		}
		if strings.Contains(entry, "/") {
			prefix, err := netip.ParsePrefix(entry)
			if err != nil {
				panic(fmt.Sprintf("zen: invalid TrustedProxies entry %q: %v", entry, err))
			}
			if addr := prefix.Addr(); addr.Is4In6() && prefix.Bits() >= 96 {
				prefix = netip.PrefixFrom(addr.Unmap(), prefix.Bits()-96)
			}
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			panic(fmt.Sprintf("zen: invalid TrustedProxies entry %q: %v", entry, err))
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes
}
