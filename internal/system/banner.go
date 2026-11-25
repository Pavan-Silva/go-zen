// Package system provides build-time metadata (version, banner) for the zen framework.
package system

import (
	"net"
	"os"
)

// Version is the current release version.
// Override at build time with -ldflags "-X github.com/Pavan-Silva/go-zen/v2/internal/system.Version=<version>".
var Version = "1.6.0"

// Banner returns the startup banner for addr; secure selects an https URL.
func Banner(addr string, secure bool) string {
	orange, gray, reset := "\033[38;2;206;145;120m", "\033[38;2;140;140;140m", "\033[0m"
	if os.Getenv("NO_COLOR") != "" {
		orange, gray, reset = "", "", ""
	}

	return "\n" +
		orange + "▌" + reset + " ZEN  " + gray + "v" + Version + reset + "\n" +
		orange + "▌" + reset + " " + gray + "Server listening on:" + reset + " " + displayURL(addr, secure) + "\n\n"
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
