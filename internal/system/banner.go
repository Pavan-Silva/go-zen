// Package system provides build-time metadata (version, banner) for the zen framework.
package system

import (
	"net"
	"os"
)

// Version is the current release version.
// Override at build time with -ldflags "-X github.com/Pavan-Silva/go-zen/v2/internal/system.Version=<version>".
var Version = "2.1.0"

// Banner returns the startup banner for addr; secure selects an https URL.
func Banner(addr string, secure bool) string {
	lightClay, brandClay, bright, dim, reset :=
		"\033[38;2;224;168;128m",
		"\033[38;2;192;120;80m",
		"\033[38;2;230;230;230m",
		"\033[38;2;140;140;140m",
		"\033[0m"
	if os.Getenv("NO_COLOR") != "" {
		lightClay, brandClay, bright, dim, reset = "", "", "", "", ""
	}

	return "\n" +
		"  " + lightClay + "▼" + reset + "   " + bright + "ZEN" + reset + "  " + dim + "v" + Version + reset + "\n" +
		"  " + brandClay + "▲" + reset + "\n" +
		"      " + dim + "Server listening on" + reset + "\n" +
		"      " + lightClay + "➜" + reset + "  " + lightClay + displayURL(addr, secure) + reset + "\n\n"
}

// displayURL normalizes a listen address into a URL that opens in a browser.
// Wildcard hosts (:8080, 0.0.0.0:8080, [::]:8080) map to localhost.
func displayURL(addr string, secure bool) string {
	scheme := "http"
	if secure {
		scheme = "https"
	}

	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return scheme + "://" + addr
	}
	if host == "" || net.ParseIP(host).IsUnspecified() {
		host = "localhost"
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}
