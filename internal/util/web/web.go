// Package web holds HTTP helpers shared by the OAuth endpoints and the auth middleware.
package web

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// SanitizeForLog strips CR and LF so user-controlled values cannot forge log lines.
func SanitizeForLog(value string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(value)
}

// BaseURL returns scheme://host[:port] for the incoming request, omitting default ports.
//
// X-Forwarded-Proto/-Host/-Port are honoured only when the direct peer is on a private or loopback
// address (an ingress controller or sidecar), as is typical behind a Kubernetes ingress. Without this, the OAuth metadata would advertise
// http:// URLs for an https:// deployment.
func BaseURL(req *http.Request) string {
	scheme := "http"
	if req.TLS != nil {
		scheme = "https"
	}

	host, port := splitHostPort(req.Host)

	if isTrustedProxy(req.RemoteAddr) {
		if proto := firstHeaderValue(req, "X-Forwarded-Proto"); proto != "" {
			scheme = strings.ToLower(proto)
			port = ""
		}

		if forwardedHost := firstHeaderValue(req, "X-Forwarded-Host"); forwardedHost != "" {
			host, port = splitHostPort(forwardedHost)
		}

		if forwardedPort := firstHeaderValue(req, "X-Forwarded-Port"); forwardedPort != "" {
			port = forwardedPort
		}
	}

	if port == "" || (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		return scheme + "://" + host
	}

	return scheme + "://" + net.JoinHostPort(strings.Trim(host, "[]"), port)
}

func splitHostPort(hostPort string) (string, string) {
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil {
		return hostPort, ""
	}

	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}

	return host, port
}

func firstHeaderValue(req *http.Request, name string) string {
	value, _, _ := strings.Cut(req.Header.Get(name), ",")

	return strings.TrimSpace(value)
}

func isTrustedProxy(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}

	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}

	addr = addr.Unmap()

	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast()
}
