package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestFetchRejectsLoopback(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer srv.Close()

	f := NewURLFetcher()
	for _, u := range []string{srv.URL, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		_, err := f.Fetch(context.Background(), u)
		if !errors.Is(err, errBlockedAddress) {
			t.Fatalf("Fetch(%s) error = %v, want errBlockedAddress", u, err)
		}
	}
	if hit {
		t.Fatal("the loopback server was reached")
	}
}

func TestFetchRejectsRedirectToPrivate(t *testing.T) {
	for _, target := range []string{
		"http://10.0.0.1:9/x",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:192.168.1.1]:9/",
		"http://100.64.0.1:9/",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target, http.StatusFound)
		}))
		f := NewURLFetcher()
		// Let the test server itself through; the redirect target must
		// still be refused at connect time.
		f.allowAddr = func(a netip.Addr) bool { return a == netip.MustParseAddr("127.0.0.1") }
		_, err := f.Fetch(context.Background(), srv.URL)
		srv.Close()
		if !errors.Is(err, errBlockedAddress) {
			t.Fatalf("redirect to %s: error = %v, want errBlockedAddress", target, err)
		}
	}
}

func TestFetchRejectsNonHTTP(t *testing.T) {
	f := NewURLFetcher()
	for _, u := range []string{"file:///etc/passwd", "ftp://example.com/a.png", "gopher://x", "//example.com/a.png", "not a url"} {
		_, err := f.Fetch(context.Background(), u)
		if !errors.Is(err, errUnsupportedURL) {
			t.Fatalf("Fetch(%q) error = %v, want errUnsupportedURL", u, err)
		}
	}

	// A redirect to another scheme is refused too.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	defer srv.Close()
	f.AllowPrivate = true
	if _, err := f.Fetch(context.Background(), srv.URL); err == nil {
		t.Fatal("redirect to file:// was followed")
	}
}

func TestFetchLimits(t *testing.T) {
	big := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// No Content-Length: the limit must hold while streaming.
		w.Header().Set("Content-Type", "application/octet-stream")
		chunk := make([]byte, 1<<20)
		for i := 0; i <= maxUploadSize>>20; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	declared := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "999999999")
	})
	loops := 0
	var loop http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
		loops++
		http.Redirect(w, r, "/again", http.StatusFound)
	}
	notFound := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })

	cases := []struct {
		name string
		h    http.Handler
		want error
	}{
		{"streamed body over the limit", big, errUploadTooLarge},
		{"declared length over the limit", declared, errUploadTooLarge},
		{"redirect loop", loop, errTooManyRedirects},
		{"HTTP error", notFound, errFetchStatus},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.h)
			defer srv.Close()
			f := NewURLFetcher()
			f.AllowPrivate = true
			_, err := f.Fetch(context.Background(), srv.URL)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
	if loops != maxRedirects+1 {
		t.Fatalf("redirect loop made %d requests, want %d", loops, maxRedirects+1)
	}
}

func TestFetcherTimeoutAndNoProxy(t *testing.T) {
	f := NewURLFetcher()
	if f.Client.Timeout != fetchTimeout || fetchTimeout.Seconds() != 30 {
		t.Fatalf("timeout = %v", f.Client.Timeout)
	}
	tr, ok := f.Client.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatal("the fetcher must not use a proxy: the address check would see the proxy, not the target")
	}
}

func TestPublicAddress(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.8.9.10", "::1", "0.0.0.0", "::", "0.1.2.3",
		"10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.0.1",
		"169.254.169.254", "fe80::1", "fc00::1", "fd00:ec2::254",
		"100.64.0.1", "100.127.255.255", "100.100.100.200",
		"224.0.0.1", "ff02::1", "255.255.255.255", "240.0.0.1",
		"198.18.0.1", "192.0.0.1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254",
		"64:ff9b::a00:1", "64:ff9b::7f00:1", "::7f00:1", "64:ff9b:1::a00:1", "2002:7f00:1::", "2002:a00:1::",
	}
	allowed := []string{"8.8.8.8", "1.1.1.1", "100.128.0.1", "172.32.0.1", "2606:4700:4700::1111", "::ffff:8.8.8.8", "64:ff9b::808:808"}
	for _, s := range blocked {
		if isPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s counted as public", s)
		}
	}
	for _, s := range allowed {
		if !isPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s counted as non-public", s)
		}
	}
}
