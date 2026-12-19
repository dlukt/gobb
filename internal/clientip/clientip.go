// Package clientip resolves the effective client IP for HTTP requests while
// honoring explicitly trusted proxy prefixes.
package clientip

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Resolve returns the effective client IP for r. Direct connections use the
// request peer address. Forwarding headers are consulted only when the peer is
// inside one of trusted, walking X-Forwarded-For from right to left and
// skipping trusted hops.
func Resolve(r *http.Request, trusted []netip.Prefix) string {
	if r == nil {
		return ""
	}
	peer, ok := parseAddress(r.RemoteAddr)
	if !ok {
		return ""
	}
	if !isTrusted(peer, trusted) {
		return peer.String()
	}
	if values := r.Header.Values("X-Forwarded-For"); len(values) > 0 {
		if raw := strings.TrimSpace(strings.Join(values, ",")); raw != "" {
			parts := strings.Split(raw, ",")
			var leftmost netip.Addr
			for i := len(parts) - 1; i >= 0; i-- {
				addr, ok := parseAddress(strings.TrimSpace(parts[i]))
				if !ok {
					return peer.String()
				}
				leftmost = addr
				if !isTrusted(addr, trusted) {
					return addr.String()
				}
			}
			if leftmost.IsValid() {
				return leftmost.String()
			}
		}
	}
	if raw := strings.TrimSpace(r.Header.Get("X-Real-IP")); raw != "" {
		if addr, ok := parseAddress(raw); ok {
			return addr.String()
		}
	}
	return peer.String()
}

func parseAddress(raw string) (netip.Addr, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return netip.Addr{}, false
	}
	if addr, err := netip.ParseAddr(raw); err == nil {
		return addr.Unmap(), true
	}
	host, _, err := net.SplitHostPort(raw)
	if err != nil {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isTrusted(addr netip.Addr, trusted []netip.Prefix) bool {
	if !addr.IsValid() {
		return false
	}
	for _, prefix := range trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
