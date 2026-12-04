package middleware

import (
	"net/http"
	"net/netip"

	"github.com/labstack/echo/v4"
)

// cloudflareRanges are Cloudflare's edge addresses, from
// https://www.cloudflare.com/ips/ (update when Cloudflare changes them).
var cloudflareRanges = mustPrefixes(
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
	"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
)

func mustPrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		out[i] = netip.MustParsePrefix(c)
	}
	return out
}

func isCloudflare(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range cloudflareRanges {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// CloudflareIPExtractor wraps base, which finds the address that connected to
// us or to our reverse proxy. When that address is a Cloudflare edge, the
// visitor's real address is in CF-Connecting-IP. Only Cloudflare can connect
// from those ranges, so nobody else can choose the IP they are counted as.
func CloudflareIPExtractor(base echo.IPExtractor) echo.IPExtractor {
	return func(req *http.Request) string {
		peer := base(req)
		if !isCloudflare(peer) {
			return peer
		}
		cf, err := netip.ParseAddr(req.Header.Get("CF-Connecting-IP"))
		if err != nil {
			return peer
		}
		return cf.Unmap().String()
	}
}
