package api

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

type payHandler struct {
	st  *store.Store
	cfg Config
}

// registerPay registers the gateway callbacks and, when mock payments are
// allowed, the mock gateway page. They live outside /shop/api: the bank
// posts to them and the buyer's browser lands on them.
func registerPay(e *echo.Echo, st *store.Store, cfg Config) {
	h := payHandler{st, cfg}
	e.Any("/shop/pay/:provider/ok", h.browserReturn)
	e.Any("/shop/pay/:provider/fail", h.browserReturn)
	e.POST("/shop/pay/cpay/push", h.cpayPush)
	if st != nil && st.MockAllowed {
		e.GET(payments.MockURL, h.mock)
		e.POST(payments.MockURL, h.mock)
	}
}

// callbackValues parses the query and the form body.
func callbackValues(c echo.Context) (url.Values, error) {
	r := c.Request()
	r.Body = http.MaxBytesReader(c.Response(), r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	return r.Form, nil
}

func flatten(v url.Values) map[string]string {
	m := make(map[string]string, len(v))
	for k, vs := range v {
		if len(vs) > 0 {
			m[k] = vs[0]
		}
	}
	return m
}

func badCallback(c echo.Context) error {
	return c.String(http.StatusBadRequest, "Invalid payment callback.")
}

// verified finds the attempt the callback v is for and verifies v with the
// provider, mode and secret recorded on that attempt. provider is the route's.
func (h payHandler) verified(c echo.Context, provider string, v url.Values, ch payments.Channel) (payments.Result, store.Attempt, bool) {
	prov, ok := payments.Get(provider)
	if !ok {
		return payments.Result{}, store.Attempt{}, false
	}
	ref, err := prov.FormReference(flatten(v))
	if err != nil {
		return payments.Result{}, store.Attempt{}, false
	}
	ctx := c.Request().Context()
	a, err := h.st.AttemptByReference(ctx, ref)
	if err != nil || a.Provider != provider {
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			c.Logger().Errorf("pay: attempt: %v", err)
		}
		return payments.Result{}, store.Attempt{}, false
	}
	if a.Mode == string(payments.ModeMock) && !h.st.MockAllowed {
		c.Logger().Warnf("pay: attempt %d: mock callback refused, mock payments are off", a.ID)
		return payments.Result{}, store.Attempt{}, false
	}
	set, sec, err := h.st.AttemptCredentials(ctx, a)
	if err != nil {
		c.Logger().Errorf("pay: credentials for attempt %d: %v", a.ID, err)
		return payments.Result{}, store.Attempt{}, false
	}
	res, err := prov.VerifyCallback(set, sec, v, ch)
	if err != nil || res.Reference != a.Reference {
		c.Logger().Warnf("pay: attempt %d: callback rejected: %v", a.ID, err)
		return payments.Result{}, store.Attempt{}, false
	}
	return res, a, true
}

func (h payHandler) apply(c echo.Context, res payments.Result) (store.Order, bool) {
	o, err := h.st.ApplyPaymentResult(c.Request().Context(), res, clock(h.cfg))
	if err != nil {
		c.Logger().Errorf("pay: result for %s not applied: %v", res.Reference, err)
		return store.Order{}, false
	}
	return o, true
}

// browserReturn — ANY /shop/pay/:provider/ok|fail: the buyer's browser coming
// back from the gateway. 303 to the order page with pay=ok|failed|pending.
func (h payHandler) browserReturn(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	v, err := callbackValues(c)
	if err != nil {
		return badCallback(c)
	}
	res, _, ok := h.verified(c, c.Param("provider"), v, payments.ChannelBrowser)
	if !ok {
		return badCallback(c)
	}
	o, ok := h.apply(c, res)
	if !ok {
		return badCallback(c)
	}
	state := "pending"
	switch {
	case o.PaidAt != nil && o.Status != store.StatusCancelled:
		state = "ok"
	case res.Status == payments.StatusFailed:
		state = "failed"
	}
	target := strings.TrimRight(h.cfg.PublicURL, "/") + "/" + url.PathEscape(o.Lang) + "/order.html?t=" +
		url.QueryEscape(o.Token) + "&pay=" + state
	return c.Redirect(http.StatusSeeOther, target)
}

// cpayPush — POST /shop/pay/cpay/push: cPay's server-to-server callback. For
// a production attempt it must come from COMMERCE_CPAY_PUSH_CIDRS.
func (h payHandler) cpayPush(c echo.Context) error {
	v, err := callbackValues(c)
	if err != nil {
		return badCallback(c)
	}
	prov, _ := payments.Get("cpay")
	ref, err := prov.FormReference(flatten(v))
	if err != nil {
		return badCallback(c)
	}
	if a, err := h.st.AttemptByReference(c.Request().Context(), ref); err == nil &&
		a.Mode == string(payments.ModeProd) && !h.pushAllowed(c) {
		c.Logger().Warnf("pay: cpay push for attempt %d from a disallowed address", a.ID)
		return c.String(http.StatusForbidden, "Forbidden.")
	}
	res, _, ok := h.verified(c, "cpay", v, payments.ChannelPush)
	if !ok {
		return badCallback(c)
	}
	if _, ok := h.apply(c, res); !ok {
		return badCallback(c)
	}
	return c.String(http.StatusOK, "OK")
}

// pushAllowed reports whether the request's client address is in
// CPayPushCIDRs. X-Forwarded-For (its last entry, the one Folio adds) is
// trusted only from loopback.
func (h payHandler) pushAllowed(c echo.Context) bool {
	ip, ok := clientAddr(c.Request())
	return ok && slices.ContainsFunc(h.cfg.CPayPushCIDRs, func(p netip.Prefix) bool { return p.Contains(ip) })
}

func clientAddr(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	ip = ip.Unmap()
	if ip.IsLoopback() {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			parts := strings.Split(xff[len(xff)-1], ",")
			fwd, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1]))
			if err != nil {
				return netip.Addr{}, false
			}
			return fwd.Unmap(), true
		}
	}
	return ip, true
}
