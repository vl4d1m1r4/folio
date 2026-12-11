// Package emails renders the emails Folio sends: the order emails for
// commerce events, the contact form notification and the test email.
//
// The HTML lives in templates/*.html (html/template, embedded in the
// binary): layout.html is the frame and each email defines its "content".
// The words come from the translatable ui_strings (Defaults are the English
// ones), so no email text is written in Go.
package emails

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"strconv"
	"strings"

	"folio/internal/commerce"
)

type (
	Order     = commerce.Order
	OrderLine = commerce.OrderLine
)

// Order email kinds.
const (
	KindConfirmation = "confirmation" // buyer: order placed
	KindOwner        = "owner"        // shop owner: new order
	KindShipped      = "shipped"      // buyer: order shipped
	KindCancelled    = "cancelled"    // buyer: order cancelled
)

// Defaults are the English ui_strings the emails use. The same keys and
// values are seeded in cmd/server/main.go (a test there checks) and listed
// in site/src/_data/i18n.js and the admin's Translations tab.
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
	"email_contact_subject":         "New contact from {name}",
	"email_contact_name":            "Name",
	"email_contact_email":           "Email",
	"email_contact_company":         "Company",
	"email_contact_phone":           "Phone",
	"email_contact_message":         "Message",
	"email_test_subject":            "Test email from {site}",
	"email_test_intro":              "This is a test email sent from your site's admin panel.",
	"email_test_success":            "If you received it, email delivery works.",
}

//go:embed templates/*.html
var files embed.FS

// templates holds one set per email, each parsed with the layout.
var templates = map[string]*template.Template{}

func init() {
	for _, name := range []string{"order", "contact", "test"} {
		templates[name] = template.Must(template.New(name).ParseFS(files, "templates/layout.html", "templates/"+name+".html"))
	}
}

// render executes the named email's layout with data.
func render(name string, data any) (string, error) {
	var b bytes.Buffer
	if err := templates[name].ExecuteTemplate(&b, "layout", data); err != nil {
		return "", fmt.Errorf("render %s email: %w", name, err)
	}
	return b.String(), nil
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

// texts fills the gaps in s from Defaults, so a template never prints an
// empty label.
func texts(s map[string]string) map[string]string {
	out := make(map[string]string, len(Defaults))
	for k, v := range Defaults {
		if s[k] != "" {
			v = s[k]
		}
		out[k] = v
	}
	return out
}

// subject replaces the {placeholders} of a subject string and flattens it to
// one line: a line break in a translation must not reach the mail headers.
func subject(format string, vars map[string]string) string {
	for k, v := range vars {
		format = strings.ReplaceAll(format, "{"+k+"}", v)
	}
	return strings.Join(strings.Fields(format), " ")
}

type orderLine struct {
	Title string
	Qty   int
	Total string
}

// orderData is what templates/order.html is executed with.
type orderData struct {
	T                    map[string]string
	Subject, Intro       string
	Lines                []orderLine
	Shipping, Total, VAT string
	COD                  bool
	Address              []string
	Note                 string
}

// Render returns the subject and HTML body of one order email kind for the
// order. The template escapes every value in the body; the subject is plain
// text. An unknown kind gives empty strings.
func Render(kind string, o Order, s map[string]string) (subj, body string, err error) {
	t := texts(s)
	number := strconv.FormatInt(o.Number, 10)
	vars := map[string]string{"number": number}
	money := func(minor int64) string { return FormatMoney(minor, o.Currency) }

	var subjectKey, introKey string
	switch kind {
	case KindConfirmation:
		subjectKey, introKey = "email_order_confirmed_subject", "email_order_confirmed_intro"
	case KindOwner:
		subjectKey = "email_owner_new_order_subject"
	case KindShipped:
		subjectKey, introKey = "email_order_shipped_subject", "email_order_shipped_intro"
	case KindCancelled:
		subjectKey, introKey = "email_order_cancelled_subject", "email_order_cancelled_intro"
	default:
		return "", "", nil
	}
	d := orderData{
		T:        t,
		Subject:  subject(t[subjectKey], vars),
		Shipping: money(o.Shipping),
		Total:    money(o.Total),
		VAT:      money(o.VATTotal),
		COD:      (kind == KindConfirmation || kind == KindOwner) && o.PaymentMethod == commerce.PaymentCOD,
	}
	if introKey != "" {
		d.Intro = strings.ReplaceAll(t[introKey], "{number}", number)
	}
	for _, l := range o.Lines {
		d.Lines = append(d.Lines, orderLine{Title: l.Title, Qty: l.Qty, Total: money(l.LineTotalMinor)})
	}
	addr := []string{o.Buyer.Name, o.Address.Line1, o.Address.Line2,
		strings.TrimSpace(o.Address.PostalCode + " " + o.Address.City), o.Address.Country}
	if kind == KindOwner {
		// The owner needs the buyer's contact details and note.
		addr = append(addr, o.Buyer.Email, o.Buyer.Phone)
		d.Note = o.Note
	}
	for _, part := range addr {
		if part != "" {
			d.Address = append(d.Address, part)
		}
	}
	body, err = render("order", d)
	if err != nil {
		return "", "", err
	}
	return d.Subject, body, nil
}

// Contact is a contact form message.
type Contact struct {
	Name, Email, Company, Phone, Message string
}

type contactRow struct{ Label, Value string }

// contactData is what templates/contact.html is executed with.
type contactData struct {
	Subject string
	Rows    []contactRow
}

// RenderContact returns the subject and HTML body of the owner's
// notification of a contact form message. Empty optional fields are left
// out.
func RenderContact(m Contact, s map[string]string) (subj, body string, err error) {
	t := texts(s)
	d := contactData{Subject: subject(t["email_contact_subject"], map[string]string{"name": m.Name})}
	for _, r := range []contactRow{
		{t["email_contact_name"], m.Name},
		{t["email_contact_email"], m.Email},
		{t["email_contact_company"], m.Company},
		{t["email_contact_phone"], m.Phone},
		{t["email_contact_message"], m.Message},
	} {
		if r.Value != "" {
			d.Rows = append(d.Rows, r)
		}
	}
	body, err = render("contact", d)
	if err != nil {
		return "", "", err
	}
	return d.Subject, body, nil
}

// testData is what templates/test.html is executed with.
type testData struct{ T map[string]string }

// RenderTest returns the subject and HTML body of the test email; site is
// the site's title, for the subject's {site}.
func RenderTest(site string, s map[string]string) (subj, body string, err error) {
	t := texts(s)
	body, err = render("test", testData{T: t})
	if err != nil {
		return "", "", err
	}
	return subject(t["email_test_subject"], map[string]string{"site": site}), body, nil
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
