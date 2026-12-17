package api

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

// mockReturnURLs names, per provider, the form fields holding the ok and
// fail return URLs.
var mockReturnURLs = map[string][2]string{
	"cpay": {"PaymentOKURL", "PaymentFailURL"},
	"halk": {"okUrl", "failUrl"},
}

type mockField struct{ Name, Value string }

func sortedFields(m map[string]string) []mockField {
	out := make([]mockField, 0, len(m))
	for k, v := range m {
		out = append(out, mockField{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

var mockPage = template.Must(template.New("mock").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>Mock payment</title>
<style>body{font-family:system-ui,sans-serif;max-width:28rem;margin:3rem auto;padding:0 1rem}
dt{font-weight:600}dd{margin:0 0 .75rem}button{padding:.5rem 1rem;margin-right:.5rem}</style></head>
<body><h1>Mock card payment</h1><p>Test gateway: no money is taken.</p>
<dl><dt>Provider</dt><dd>{{.Provider}}</dd><dt>Merchant</dt><dd>{{.Merchant}}</dd>
<dt>Amount</dt><dd>{{.Amount}}</dd><dt>Reference</dt><dd>{{.Reference}}</dd></dl>
<form method="post" action="{{.Action}}">{{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">
{{end}}<button type="submit" name="action" value="approve">Approve</button>
<button type="submit" name="action" value="decline">Decline</button></form>
</body></html>
`))

var mockSubmit = template.Must(template.New("submit").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="robots" content="noindex"><title>Returning to the shop</title></head>
<body onload="document.forms[0].submit()"><form method="post" action="{{.Action}}">{{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">
{{end}}<noscript><button type="submit">Continue</button></noscript></form></body></html>
`))

// mock — GET|POST /shop/pay/mock: the built-in gateway, only with
// COMMERCE_PAYMENT_MOCK. It accepts only a form the shop issued for a mock
// attempt (checked by the provider's own MockReturn), shows it with Approve
// and Decline, and on a choice posts the signed return to the ok or fail URL.
func (h payHandler) mock(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	v, err := callbackValues(c)
	if err != nil {
		return badCallback(c)
	}
	fields := flatten(v)
	action := fields["action"]
	delete(fields, "action")

	ctx := c.Request().Context()
	var (
		prov payments.Provider
		a    store.Attempt
	)
	for _, id := range payments.IDs() {
		p, _ := payments.Get(id)
		ref, err := p.FormReference(fields)
		if err != nil {
			continue
		}
		if found, err := h.st.AttemptByReference(ctx, ref); err == nil && found.Provider == id {
			prov, a = p, found
			break
		} else if err != nil && !errors.Is(err, store.ErrNotFound) {
			c.Logger().Errorf("pay mock: attempt: %v", err)
			return c.String(http.StatusInternalServerError, "Internal error.")
		}
	}
	if prov == nil || a.Mode != string(payments.ModeMock) {
		return badCallback(c)
	}
	set, sec, err := h.st.AttemptCredentials(ctx, a)
	if err != nil {
		return badCallback(c)
	}
	form := payments.Form{URL: payments.MockURL, Fields: fields}
	if action != "approve" && action != "decline" {
		// Verify the issued form before showing it.
		if _, err := prov.MockReturn(set, sec, form, false); err != nil {
			return badCallback(c)
		}
		return c.HTML(http.StatusOK, render(mockPage, map[string]any{
			"Provider": prov.ID(), "Merchant": set.MerchantName, "Reference": a.Reference,
			"Amount": fmt.Sprintf("%d.%02d %s", a.AmountMinor/100, a.AmountMinor%100, a.Currency),
			"Action": payments.MockURL, "Fields": sortedFields(fields),
		}))
	}
	out, err := prov.MockReturn(set, sec, form, action == "approve")
	if err != nil {
		return badCallback(c)
	}
	// Record the choice so a status query finds it even if the return
	// below never reaches the shop.
	if err := h.st.RecordMockOutcome(ctx, a.Reference, action == "approve"); err != nil {
		c.Logger().Errorf("pay mock: record outcome: %v", err)
		return c.String(http.StatusInternalServerError, "Internal error.")
	}
	keys := mockReturnURLs[prov.ID()]
	target := fields[keys[0]]
	if action == "decline" {
		target = fields[keys[1]]
	}
	if u, err := url.Parse(target); err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "") {
		return badCallback(c)
	}
	return c.HTML(http.StatusOK, render(mockSubmit, map[string]any{"Action": target, "Fields": sortedFields(flatten(out))}))
}

func render(t *template.Template, data any) string {
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "Internal error."
	}
	return b.String()
}
