package otel

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/Pavan-Silva/go-zen/v2"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

func routeFromPattern(pattern string) string {
	if i := strings.IndexByte(pattern, '/'); i >= 0 {
		return pattern[i:]
	}
	return ""
}

func standardMethod(method string) (attribute.KeyValue, bool) {
	switch method {
	case http.MethodConnect:
		return semconv.HTTPRequestMethodConnect, true
	case http.MethodDelete:
		return semconv.HTTPRequestMethodDelete, true
	case http.MethodGet:
		return semconv.HTTPRequestMethodGet, true
	case http.MethodHead:
		return semconv.HTTPRequestMethodHead, true
	case http.MethodOptions:
		return semconv.HTTPRequestMethodOptions, true
	case http.MethodPatch:
		return semconv.HTTPRequestMethodPatch, true
	case http.MethodPost:
		return semconv.HTTPRequestMethodPost, true
	case http.MethodPut:
		return semconv.HTTPRequestMethodPut, true
	case http.MethodTrace:
		return semconv.HTTPRequestMethodTrace, true
	case "QUERY":
		return semconv.HTTPRequestMethodQuery, true
	default:
		return attribute.KeyValue{}, false
	}
}

// methodAttrs returns the standard semconv method attribute and the original
// method attribute for non-standard or non-canonical methods.
func methodAttrs(method string) (attribute.KeyValue, attribute.KeyValue) {
	if method == "" {
		return semconv.HTTPRequestMethodOther, attribute.KeyValue{}
	}
	if standard, ok := standardMethod(method); ok {
		return standard, attribute.KeyValue{}
	}
	if standard, ok := standardMethod(strings.ToUpper(method)); ok {
		return standard, semconv.HTTPRequestMethodOriginal(method)
	}
	return semconv.HTTPRequestMethodOther, semconv.HTTPRequestMethodOriginal(method)
}

func spanMethod(method string) string {
	if standard, ok := standardMethod(strings.ToUpper(method)); ok {
		return standard.Value.AsString()
	}
	return "HTTP"
}

func defaultSpanNameFormatter(c *zen.Ctx) string {
	method := spanMethod(c.Request.Method)
	route := routeFromPattern(c.Request.Pattern)
	if route != "" {
		return method + " " + route
	}
	return method
}

// splitHostPort splits a host or host:port, supporting bracketed IPv6. It
// returns port 0 when no valid numeric port is present.
func splitHostPort(hostport string) (string, int) {
	if strings.HasPrefix(hostport, "[") {
		addrEnd := strings.LastIndexByte(hostport, ']')
		if addrEnd < 0 {
			return "", 0
		}
		if i := strings.LastIndexByte(hostport[addrEnd:], ':'); i < 0 {
			return hostport[1:addrEnd], 0
		}
	} else if !strings.Contains(hostport, ":") {
		return hostport, 0
	}

	host, pStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return host, 0
	}
	p, err := strconv.ParseUint(pStr, 10, 16)
	if err != nil {
		return host, 0
	}
	return host, int(p)
}

func serverAddressPort(serverName, reqHost string) (string, int) {
	if serverName != "" {
		host, port := splitHostPort(serverName)
		if port == 0 {
			_, port = splitHostPort(reqHost)
		}
		return host, port
	}
	return splitHostPort(reqHost)
}

func requiredPort(https bool, port int) int {
	if https {
		if port > 0 && port != 443 {
			return port
		}
		return 0
	}
	if port > 0 && port != 80 {
		return port
	}
	return 0
}

func protocolAttrs(proto string) []attribute.KeyValue {
	name, version, _ := strings.Cut(proto, "/")
	name = strings.ToLower(name)
	var attrs []attribute.KeyValue
	if name != "" && name != "http" {
		attrs = append(attrs, semconv.NetworkProtocolName(name))
	}
	if version != "" {
		if name == "http" {
			switch version {
			case "2", "2.0":
				version = "2"
			case "3", "3.0":
				version = "3"
			}
		}
		attrs = append(attrs, semconv.NetworkProtocolVersion(version))
	}
	return attrs
}

func requestAttrs(serverName string, c *zen.Ctx) []attribute.KeyValue {
	r := c.Request
	standard, original := methodAttrs(r.Method)
	attrs := make([]attribute.KeyValue, 0, 12)
	attrs = append(attrs, standard)
	if original.Key != "" {
		attrs = append(attrs, original)
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	attrs = append(attrs, semconv.URLScheme(scheme))
	if r.URL != nil && r.URL.Path != "" {
		attrs = append(attrs, semconv.URLPath(r.URL.Path))
	}

	host, port := serverAddressPort(serverName, r.Host)
	if host != "" {
		attrs = append(attrs, semconv.ServerAddress(host))
	}
	if port = requiredPort(r.TLS != nil, port); port > 0 {
		attrs = append(attrs, semconv.ServerPort(port))
	}

	peerHost, peerPort := splitHostPort(r.RemoteAddr)
	if peerHost != "" {
		attrs = append(attrs, semconv.NetworkPeerAddress(peerHost))
	}
	if peerPort > 0 {
		attrs = append(attrs, semconv.NetworkPeerPort(peerPort))
	}

	attrs = append(attrs, protocolAttrs(r.Proto)...)
	if ua := r.UserAgent(); ua != "" {
		attrs = append(attrs, semconv.UserAgentOriginal(ua))
	}
	// client.address is the resolved client IP: forwarding headers apply only
	// when Config.TrustedProxies covers the direct peer; otherwise it is the
	// network peer. network.peer.address always remains the direct peer.
	if clientIP := c.ClientIP(); clientIP != "" {
		attrs = append(attrs, semconv.ClientAddress(clientIP))
	}
	if route := routeFromPattern(r.Pattern); route != "" {
		attrs = append(attrs, semconv.HTTPRoute(route))
	}
	return attrs
}

func responseAttrs(status int, written int64) []attribute.KeyValue {
	attrs := []attribute.KeyValue{semconv.HTTPResponseStatusCode(status)}
	if written > 0 {
		attrs = append(attrs, semconv.HTTPResponseBodySize(int(written)))
	}
	return attrs
}

func serverStatus(code int) (codes.Code, string) {
	if code < 100 || code >= 600 {
		return codes.Error, fmt.Sprintf("Invalid HTTP status code %d", code)
	}
	if code >= 500 {
		return codes.Error, ""
	}
	return codes.Unset, ""
}
