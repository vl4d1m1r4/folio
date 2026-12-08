package handlers

import (
	"context"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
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
)

// ShopProxy forwards /shop/* to the commerce service. Paths are cleaned
// first, and anything that would leave /shop/ (e.g. /shop/../internal/...)
// is a 404 that never reaches commerce.
func ShopProxy(cfg CommerceConfig) echo.HandlerFunc {
	proxy := newCommerceProxy(cfg, func(pr *httputil.ProxyRequest) {
		pr.Out.Header.Del("Authorization")
	})
	return func(c echo.Context) error {
		clean := path.Clean(c.Request().URL.Path)
		if !strings.HasPrefix(clean, shopPrefix) {
			return echo.ErrNotFound
		}
		return serveProxy(c, proxy, clean)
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
	return func(c echo.Context) error {
		clean := path.Clean(c.Request().URL.Path)
		if !strings.HasPrefix(clean, adminShopPrefix) {
			return echo.ErrNotFound
		}
		return serveProxy(c, proxy, internalAdmin+strings.TrimPrefix(clean, adminShopPrefix))
	}
}

// outPathKey carries the rewritten upstream path from the handler to Rewrite.
type outPathKey struct{}

func serveProxy(c echo.Context, proxy *httputil.ReverseProxy, outPath string) error {
	req := c.Request()
	ctx := context.WithValue(req.Context(), outPathKey{}, outPath)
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
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("[commerce proxy] %s %s: %v", r.Method, r.URL.Path, err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"the shop service is unavailable"}` + "\n"))
		},
	}
}
