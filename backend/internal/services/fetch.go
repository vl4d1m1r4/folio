package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

const (
	fetchTimeout = 30 * time.Second
	maxRedirects = 5
)

var (
	errBlockedAddress   = errors.New("the URL does not resolve to a public address")
	errUnsupportedURL   = errors.New("only absolute http and https URLs can be fetched")
	errTooManyRedirects = fmt.Errorf("stopped after %d redirects", maxRedirects)
	errFetchStatus      = errors.New("the server did not return the file")
)

// URLFetcher downloads files for agent uploads from public addresses only.
// Every connection, including each redirect hop, is checked against the
// address actually dialled, so a DNS answer that changes between checks
// (rebinding) can't reach an internal host.
type URLFetcher struct {
	Client *http.Client
	// AllowPrivate lets connections reach non-public addresses (tests).
	AllowPrivate bool
	// allowAddr, when set, lets through the addresses it accepts (tests).
	allowAddr func(netip.Addr) bool
}

// NewURLFetcher returns a fetcher with a 30 s timeout, at most 5 redirects
// (each re-checked) and no proxy, so the dialled address is the target's.
func NewURLFetcher() *URLFetcher {
	f := &URLFetcher{}
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: f.checkConn}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	f.Client = &http.Client{
		Transport: transport,
		Timeout:   fetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return errTooManyRedirects
			}
			if !fetchableURL(req.URL) {
				return errUnsupportedURL
			}
			return nil
		},
	}
	return f
}

// checkConn is the dialer's Control hook: it runs for every connection
// attempt with the resolved address about to be dialled.
func (f *URLFetcher) checkConn(network, address string, _ syscall.RawConn) error {
	if f.AllowPrivate {
		return nil
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return errBlockedAddress
	}
	addr := ap.Addr()
	if f.allowAddr != nil && f.allowAddr(addr.Unmap()) {
		return nil
	}
	if !isPublicAddr(addr) {
		return errBlockedAddress
	}
	return nil
}

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),      // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),  // CGNAT (also some cloud metadata)
	netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),  // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),    // reserved, incl. broadcast
	netip.MustParsePrefix("2001:db8::/32"),  // documentation
	netip.MustParsePrefix("100::/64"),       // discard
	netip.MustParsePrefix("::/96"),          // IPv4-compatible (deprecated)
	netip.MustParsePrefix("64:ff9b:1::/48"), // local-use NAT64
}

// Prefixes that embed an IPv4 address the packet ends up at.
var (
	nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour   = netip.MustParsePrefix("2002::/16")
)

// isPublicAddr reports whether a is a globally routable unicast address:
// not loopback, private (RFC 1918, ULA), link-local (incl. 169.254.169.254
// metadata), unspecified, multicast, CGNAT or reserved. IPv4-mapped and
// NAT64/6to4 addresses are judged by the IPv4 address they carry.
func isPublicAddr(a netip.Addr) bool {
	a = a.Unmap()
	if a.Is6() {
		b := a.As16()
		switch {
		case nat64Prefix.Contains(a):
			return isPublicAddr(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
		case sixToFour.Contains(a):
			return isPublicAddr(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}))
		}
	}
	if !a.IsValid() || a.IsUnspecified() || a.IsLoopback() || a.IsPrivate() ||
		a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsInterfaceLocalMulticast() ||
		a.IsMulticast() || !a.IsGlobalUnicast() {
		return false
	}
	for _, p := range nonPublicPrefixes {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

func fetchableURL(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.Hostname() != ""
}

// Fetch downloads rawURL, refusing bodies over maxUploadSize while reading.
func (f *URLFetcher) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !fetchableURL(u) {
		return nil, errUnsupportedURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errUnsupportedURL
	}
	req.Header.Set("User-Agent", "Folio media fetcher")
	resp, err := f.Client.Do(req)
	if err != nil {
		for _, sentinel := range []error{errBlockedAddress, errTooManyRedirects, errUnsupportedURL} {
			if errors.Is(err, sentinel) {
				return nil, sentinel
			}
		}
		return nil, fmt.Errorf("fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%w (HTTP %d)", errFetchStatus, resp.StatusCode)
	}
	if resp.ContentLength > maxUploadSize {
		return nil, errUploadTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxUploadSize+1))
	if err != nil {
		return nil, fmt.Errorf("fetch: read body: %w", err)
	}
	if len(data) > maxUploadSize {
		return nil, errUploadTooLarge
	}
	return data, nil
}
