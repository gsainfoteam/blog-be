package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// IPResolver determines the client IP of a request.
type IPResolver struct {
	// TrustHeaders enables X-Forwarded-For handling.
	TrustHeaders bool
	// TrustedProxies, if non-empty, limits header trust to peers inside these ranges.
	TrustedProxies []netip.Prefix
}

// ClientIP returns the first X-Forwarded-For value when headers are trusted
// (and the direct peer is a trusted proxy, if a list is configured); otherwise
// the direct peer address.
func (r IPResolver) ClientIP(req *http.Request) string {
	peer := peerIP(req.RemoteAddr)
	if r.TrustHeaders && r.peerTrusted(peer) {
		if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			if a, err := netip.ParseAddr(strings.TrimSpace(first)); err == nil {
				return a.Unmap().String()
			}
		}
	}
	return peer
}

func (r IPResolver) peerTrusted(peer string) bool {
	if len(r.TrustedProxies) == 0 {
		return true
	}
	a, err := netip.ParseAddr(peer)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, p := range r.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func peerIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap().String()
	}
	return host
}
