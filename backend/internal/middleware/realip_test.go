package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

func extractIP(remoteAddr, xff, cfIP string) string {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remoteAddr
	if xff != "" {
		req.Header.Set(echo.HeaderXForwardedFor, xff)
	}
	if cfIP != "" {
		req.Header.Set("CF-Connecting-IP", cfIP)
	}
	return CloudflareIPExtractor(echo.ExtractIPFromXFFHeader())(req)
}

func TestCloudflareIPExtractor(t *testing.T) {
	cases := []struct {
		name, remote, xff, cf, want string
	}{
		// client → Cloudflare → Caddy (loopback/private) → backend
		{"behind proxy, from Cloudflare v4", "127.0.0.1:5000", "162.158.1.2", "198.51.100.7", "198.51.100.7"},
		{"behind proxy, from Cloudflare v6", "172.18.0.3:5000", "2606:4700::1", "2001:db8::7", "2001:db8::7"},
		// client → Cloudflare → backend directly
		{"direct from Cloudflare", "104.16.0.9:443", "", "198.51.100.7", "198.51.100.7"},
		// Anyone not on a Cloudflare address can't pick their own IP.
		{"spoofed header via proxy", "127.0.0.1:5000", "203.0.113.9", "198.51.100.7", "203.0.113.9"},
		{"spoofed header direct", "203.0.113.9:443", "", "198.51.100.7", "203.0.113.9"},
		// From Cloudflare but the header is missing or garbage: keep the peer.
		{"no header", "127.0.0.1:5000", "162.158.1.2", "", "162.158.1.2"},
		{"invalid header", "127.0.0.1:5000", "162.158.1.2", "not-an-ip", "162.158.1.2"},
		{"not behind Cloudflare", "127.0.0.1:5000", "203.0.113.9", "", "203.0.113.9"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractIP(tc.remote, tc.xff, tc.cf); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
