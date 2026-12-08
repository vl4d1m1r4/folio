// Package shopmail renders the order emails Folio sends for commerce events.
package shopmail

import (
	"fmt"
	"html"
	"strconv"
	"strings"

	"folio/internal/commerce"
)

type (
	Order     = commerce.Order
	OrderLine = commerce.OrderLine
)

// Email kinds.
const (
	KindConfirmation = "confirmation" // buyer: order placed
	KindOwner        = "owner"        // shop owner: new order
	KindShipped      = "shipped"      // buyer: order shipped
	KindCancelled    = "cancelled"    // buyer: order cancelled
)

// Defaults are the English ui_strings the emails use. The same keys and
// values are seeded in cmd/server/main.go and listed in site/src/_data/i18n.js.
var Defaults = map[string]string{
	"email_order_confirmed_subject": "Order #{number} confirmed",
	"email_order_confirmed_intro":   "Thank you for your order. We will contact you when it ships.",
	"email_owner_new_order_subject": "New order #{number}",
	"email_order_shipped_subject":   "Your order #{number} has shipped",
	"email_order_shipped_intro":     "Your order is on its way.",
	"email_order_cancelled_subject": "Order #{number} cancelled",
	"email_order_cancelled_intro":   "Your order has been cancelled. If you have questions, reply to this email.",
	"email_items":                   "Items",
	"email_shipping":                "Shipping",
	"email_total":                   "Total",
	"email_vat_included":            "incl. VAT",
	"email_shipping_address":        "Shipping address",
	"email_payment_cod":             "Payment: cash on delivery",
}

// Strings returns the email strings for lang: the stored ui_strings for lang
// over those of the site's default language (defaultLang) over the stored
// English ones over Defaults. English has built-in values, so it never falls
// back to another language. Empty stored values fall back, as they do on the
// site.
func Strings(lang, defaultLang string, stored map[string]map[string]string) map[string]string {
	out := make(map[string]string, len(Defaults))
	for k, v := range Defaults {
		out[k] = v
	}
	layers := []string{"en"}
	for _, l := range []string{defaultLang, lang} {
		if lang != "en" && l != "" && l != layers[len(layers)-1] {
			layers = append(layers, l)
		}
	}
	for _, l := range layers {
		for k := range Defaults {
			if v := stored[l][k]; v != "" {
				out[k] = v
			}
		}
	}
	return out
}

// Render returns the subject and HTML body of one email kind for the order.
// Every order and string value is HTML-escaped in the body; the subject is
// plain text.
func Render(kind string, o Order, s map[string]string) (subject, body string) {
	get := func(key string) string {
		if v := s[key]; v != "" {
			return v
		}
		return Defaults[key]
	}
	number := strconv.FormatInt(o.Number, 10)
	sub := func(key string) string { return strings.ReplaceAll(get(key), "{number}", number) }
	esc := html.EscapeString
	money := func(minor int64) string { return esc(FormatMoney(minor, o.Currency)) }

	var intro string
	switch kind {
	case KindConfirmation:
		subject, intro = sub("email_order_confirmed_subject"), sub("email_order_confirmed_intro")
	case KindOwner:
		subject = sub("email_owner_new_order_subject")
	case KindShipped:
		subject, intro = sub("email_order_shipped_subject"), sub("email_order_shipped_intro")
	case KindCancelled:
		subject, intro = sub("email_order_cancelled_subject"), sub("email_order_cancelled_intro")
	default:
		return "", ""
	}
	// A line break in a translated subject must not reach the mail headers.
	subject = strings.Join(strings.Fields(subject), " ")

	var b strings.Builder
	b.WriteString(`<div style="font-family:sans-serif;font-size:14px;line-height:1.5;color:#111">`)
	fmt.Fprintf(&b, "<h2>%s</h2>\n", esc(subject))
	if intro != "" {
		fmt.Fprintf(&b, "<p>%s</p>\n", esc(intro))
	}

	fmt.Fprintf(&b, "<h3>%s</h3>\n", esc(get("email_items")))
	b.WriteString(`<table cellpadding="6" cellspacing="0" style="border-collapse:collapse">` + "\n")
	for _, l := range o.Lines {
		fmt.Fprintf(&b, "<tr><td>%s</td><td>× %d</td><td style=\"text-align:right\">%s</td></tr>\n",
			esc(l.Title), l.Qty, money(l.LineTotalMinor))
	}
	fmt.Fprintf(&b, "<tr><td colspan=\"2\">%s</td><td style=\"text-align:right\">%s</td></tr>\n",
		esc(get("email_shipping")), money(o.Shipping))
	fmt.Fprintf(&b, "<tr><td colspan=\"2\"><strong>%s</strong></td><td style=\"text-align:right\"><strong>%s</strong></td></tr>\n",
		esc(get("email_total")), money(o.Total))
	fmt.Fprintf(&b, "<tr><td colspan=\"2\">%s</td><td style=\"text-align:right\">%s</td></tr>\n",
		esc(get("email_vat_included")), money(o.VATTotal))
	b.WriteString("</table>\n")

	if (kind == KindConfirmation || kind == KindOwner) && o.PaymentMethod == commerce.PaymentCOD {
		fmt.Fprintf(&b, "<p>%s</p>\n", esc(get("email_payment_cod")))
	}

	fmt.Fprintf(&b, "<h3>%s</h3>\n<p>", esc(get("email_shipping_address")))
	addr := []string{o.Buyer.Name, o.Address.Line1, o.Address.Line2,
		strings.TrimSpace(o.Address.PostalCode + " " + o.Address.City), o.Address.Country}
	if kind == KindOwner {
		// The owner needs the buyer's contact details and note.
		addr = append(addr, o.Buyer.Email, o.Buyer.Phone)
	}
	first := true
	for _, part := range addr {
		if part == "" {
			continue
		}
		if !first {
			b.WriteString("<br>")
		}
		b.WriteString(esc(part))
		first = false
	}
	b.WriteString("</p>\n")
	if kind == KindOwner && o.Note != "" {
		fmt.Fprintf(&b, "<p style=\"white-space:pre-wrap\">%s</p>\n", esc(o.Note))
	}
	b.WriteString("</div>")
	return subject, b.String()
}

// FormatMoney formats minor units (two decimals) with thousands separators
// and the currency code after the amount: "1,200 MKD" when there are no
// minor units, else "1,200.50 MKD".
func FormatMoney(minor int64, currency string) string {
	sign := ""
	u := uint64(minor)
	if minor < 0 {
		sign, u = "-", uint64(-minor)
	}
	whole := strconv.FormatUint(u/100, 10)
	var g strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			g.WriteByte(',')
		}
		g.WriteRune(r)
	}
	out := sign + g.String()
	if frac := u % 100; frac != 0 {
		out += fmt.Sprintf(".%02d", frac)
	}
	return out + " " + currency
}
