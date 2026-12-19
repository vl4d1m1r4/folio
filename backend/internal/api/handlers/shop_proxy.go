package handlers

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

// CommerceConfig describes the commerce service Folio proxies to. It is read
// once in main.go from COMMERCE_ENABLED, COMMERCE_SECRET and COMMERCE_URL.
type CommerceConfig struct {
	Enabled bool
	Secret  string
	URL     *url.URL
}

const (
	shopPrefix      = "/shop/"
	adminShopPrefix = "/api/v1/admin/shop/"
	internalAdmin   = "/internal/admin/"

	// shopBodyLimit caps the request body of every public /shop/* route.
	// The largest legitimate body is a checkout: seven 200-character buyer
	// and address fields and a 1000-character note, under 30 KB even if every
	// character is sent JSON-escaped as a surrogate pair (12 bytes). Cart
	// lines live on the server, not in the body.
	shopBodyLimit = 64 << 10
)

// RegisterShopRoutes mounts the commerce proxies: /shop/* on e (body
// limited to shopBodyLimit first, then sameOrigin on writes),
// POST /shop/api/cart/items with cartLimit as well (each add can create a
// cart row), POST /shop/api/booking/hold likewise (a hold can create a
// cart), POST /shop/api/checkout with checkoutGuards as well, and /shop/* on
// the admin group, which must already apply sameOrigin and the JWT check.
// open (ShopOpen) runs first on every public route. A nil open, sameOrigin
// or cartLimit is skipped (tests).
func RegisterShopRoutes(e *echo.Echo, admin *echo.Group, cfg CommerceConfig,
	open, sameOrigin, cartLimit echo.MiddlewareFunc, checkoutGuards ...echo.MiddlewareFunc) {
	limit := bufferBody(shopBodyLimit)
	base := []echo.MiddlewareFunc{limit}
	for _, m := range []echo.MiddlewareFunc{open, sameOrigin} {
		if m != nil {
			base = append(base, m)
		}
	}
	with := func(extra ...echo.MiddlewareFunc) []echo.MiddlewareFunc {
		out := append([]echo.MiddlewareFunc{}, base...)
		for _, m := range extra {
			if m != nil {
				out = append(out, m)
			}
		}
		return out
	}
	shop := ShopProxy(cfg)
	e.POST("/shop/api/cart/items", shop, with(cartLimit)...)
	e.POST("/shop/api/booking/hold", shop, with(cartLimit)...)
	e.POST("/shop/api/checkout", shop, with(checkoutGuards...)...)
	// Bank callbacks (and the mock gateway's page) arrive cross-origin, so
	// /shop/pay/* has no sameOrigin, and no open check either: a verified
	// callback for money already taken must still be recorded. Commerce
	// verifies every callback itself.
	e.Any("/shop/pay/*", shop, limit)
	e.Any("/shop/*", shop, base...)
	admin.Any("/shop/*", AdminShopProxy(cfg))
}

// bufferBody reads the whole request body, up to limit bytes, before the
// request goes on, and answers 413 if it is longer. Unlike Echo's BodyLimit,
// which only checks a declared Content-Length up front, a streamed (chunked)
// oversized body is also refused before the proxy has sent any of it to
// commerce. The buffered body is forwarded with an exact Content-Length.
func bufferBody(limit int64) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			req := c.Request()
			if req.ContentLength > limit {
				return echo.ErrStatusRequestEntityTooLarge
			}
			if req.Body == nil || req.Body == http.NoBody {
				return next(c)
			}
			body, err := io.ReadAll(io.LimitReader(req.Body, limit+1))
			if err != nil {
				return echo.NewHTTPError(http.StatusBadRequest, "could not read the request body")
			}
			if int64(len(body)) > limit {
				return echo.ErrStatusRequestEntityTooLarge
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			req.ContentLength = int64(len(body))
			req.TransferEncoding = nil
			return next(c)
		}
	}
}

// canonicalPath returns the request path if it is already canonical (no
// percent-encoding, "." / ".." segments, "//" or trailing slash) and starts
// with prefix. Only canonical paths are proxied, so the path Echo routed on is
// exactly the path commerce sees: a variant such as /shop/api/checkout/ can't
// reach commerce's checkout while skipping the guards on Folio's route.
func canonicalPath(r *http.Request, prefix string) (string, bool) {
	p := r.URL.Path
	if r.URL.RawPath != "" || path.Clean(p) != p || !strings.HasPrefix(p, prefix) {
		return "", false
	}
	return p, true
}

// ShopProxy forwards /shop/* to the commerce service. Non-canonical paths
// (see canonicalPath), including any that would leave /shop/, are a 404 that
// never reaches commerce.
func ShopProxy(cfg CommerceConfig) echo.HandlerFunc {
	proxy := newCommerceProxy(cfg, func(pr *httputil.ProxyRequest) {
		pr.Out.Header.Del("Authorization")
	})
	return func(c echo.Context) error {
		p, ok := canonicalPath(c.Request(), shopPrefix)
		if !ok {
			return echo.ErrNotFound
		}
		return serveProxy(c, proxy, p)
	}
}

// AdminShopProxy forwards /api/v1/admin/shop/* to commerce's
// /internal/admin/*, authenticated with the shared secret. It must sit behind
// the admin JWT group. The browser's cookies and Authorization header are
// never passed on.
func AdminShopProxy(cfg CommerceConfig) echo.HandlerFunc {
	proxy := newCommerceProxy(cfg, func(pr *httputil.ProxyRequest) {
		pr.Out.Header.Del("Cookie")
		pr.Out.Header.Set("Authorization", "Bearer "+cfg.Secret)
	})
	// Commerce answers 401 only when the shared secret is wrong. The admin UI
	// treats a 401 as an expired session and logs out, so report it as a
	// gateway error instead.
	proxy.ModifyResponse = func(res *http.Response) error {
		if res.StatusCode != http.StatusUnauthorized {
			return nil
		}
		log.Printf("[commerce proxy] %s %s: commerce rejected the shared secret", res.Request.Method, res.Request.URL.Path)
		body := []byte(`{"error":"the shop service rejected the shared secret"}` + "\n")
		res.Body.Close()
		res.StatusCode = http.StatusBadGateway
		res.Status = "502 Bad Gateway"
		res.Header = http.Header{"Content-Type": {"application/json"}}
		res.ContentLength = int64(len(body))
		res.Header.Set("Content-Length", strconv.Itoa(len(body)))
		res.Body = io.NopCloser(bytes.NewReader(body))
		return nil
	}
	return func(c echo.Context) error {
		p, ok := canonicalPath(c.Request(), adminShopPrefix)
		if !ok {
			return echo.ErrNotFound
		}
		return serveProxy(c, proxy, internalAdmin+strings.TrimPrefix(p, adminShopPrefix))
	}
}

// outPathKey carries the rewritten upstream path from the handler to Rewrite.
type outPathKey struct{}

// clientIPKey carries the client address as Folio sees it (c.RealIP()).
type clientIPKey struct{}

func serveProxy(c echo.Context, proxy *httputil.ReverseProxy, outPath string) error {
	req := c.Request()
	ctx := context.WithValue(req.Context(), outPathKey{}, outPath)
	ctx = context.WithValue(ctx, clientIPKey{}, c.RealIP())
	proxy.ServeHTTP(c.Response(), req.WithContext(ctx))
	return nil
}

func newCommerceProxy(cfg CommerceConfig, headers func(*httputil.ProxyRequest)) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			p, _ := pr.In.Context().Value(outPathKey{}).(string)
			pr.Out.URL.Path = p
			pr.Out.URL.RawPath = ""
			pr.SetURL(cfg.URL)
			headers(pr)
			// Commerce takes the last X-Forwarded-For entry as the client
			// address (from loopback only). Send exactly one, overwriting
			// anything the client supplied.
			if ip, _ := pr.In.Context().Value(clientIPKey{}).(string); ip != "" {
				pr.Out.Header.Set("X-Forwarded-For", ip)
			} else {
				pr.Out.Header.Del("X-Forwarded-For")
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("[commerce proxy] %s %s: %v", r.Method, r.URL.Path, err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"the shop service is unavailable"}` + "\n"))
		},
	}
}
