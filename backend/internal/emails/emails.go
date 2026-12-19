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
	"time"
	// Appointment times are shown in IANA zones; the image may lack the
	// system zone database.
	_ "time/tzdata"

	"folio/internal/commerce"
)

type (
	Order            = commerce.Order
	OrderLine        = commerce.OrderLine
	OrderAppointment = commerce.OrderAppointment
)

// PaymentBankTransfer is commerce's bank transfer payment method.
const PaymentBankTransfer = commerce.PaymentBankTransfer

// Order email kinds.
const (
	KindConfirmation = "confirmation" // buyer: order placed
	KindOwner        = "owner"        // shop owner: new order
	KindShipped      = "shipped"      // buyer: order shipped
	KindCancelled    = "cancelled"    // buyer: order cancelled
	// KindReceived: buyer, a bank transfer order is placed and awaits payment.
	KindReceived = "received"
	// KindBookingConfirmed: buyer, a booking order's payment came in.
	KindBookingConfirmed = "booking_confirmed"
	// KindUnpaid: buyer, the order was cancelled for non-payment.
	KindUnpaid = "unpaid"
	// KindPaymentReview: shop owner, a payment came in for a cancelled order.
	KindPaymentReview = "payment_review"
)

// Appointment email kinds, rendered by RenderAppointment.
const (
	// KindAppointmentMoved: buyer, an appointment got a new time.
	KindAppointmentMoved = "appointment_moved"
	// KindAppointmentCancelled: buyer, an appointment was cancelled.
	KindAppointmentCancelled = "appointment_cancelled"
)

// ForOwner reports whether an email kind goes to the shop owner.
func ForOwner(kind string) bool {
	return kind == KindOwner || kind == KindPaymentReview
}

// Defaults are the English ui_strings the emails use. The same keys and
// values are seeded in cmd/server/main.go (a test there checks) and listed
// in site/src/_data/i18n.js and the admin's Translations tab.
var Defaults = map[string]string{
	"email_order_confirmed_subject":       "Order #{number} confirmed",
	"email_order_confirmed_intro":         "Thank you for your order. We will contact you when it ships.",
	"email_owner_new_order_subject":       "New order #{number}",
	"email_order_shipped_subject":         "Your order #{number} has shipped",
	"email_order_shipped_intro":           "Your order is on its way.",
	"email_order_cancelled_subject":       "Order #{number} cancelled",
	"email_order_cancelled_intro":         "Your order has been cancelled. If you have questions, reply to this email.",
	"email_items":                         "Items",
	"email_shipping":                      "Shipping",
	"email_total":                         "Total",
	"email_vat_included":                  "incl. VAT",
	"email_shipping_address":              "Shipping address",
	"email_payment_cod":                   "Payment: cash on delivery",
	"email_payment_bank_transfer":         "Payment: bank transfer",
	"email_order_received_subject":        "Order #{number} received",
	"email_order_received_intro":          "Thank you. Your order is reserved until {pay_by}. Please pay by bank transfer:",
	"checkout_bank_transfer_instructions": "Pay by bank transfer to account … (set this text on the Translations tab)",
	"email_booking_confirmed_subject":     "Booking #{number} confirmed",
	"email_order_unpaid_subject":          "Order #{number} cancelled — not paid",
	"email_order_unpaid_intro":            "We did not receive payment in time, so your booking was released.",
	"email_owner_payment_review_subject":  "Late payment on cancelled order #{number}",
	"email_appointment":                   "Appointment",
	"email_appointment_with":              "with {name}",
	"email_appointment_moved_subject":     "Your appointment has moved",
	"email_appointment_cancelled_subject": "Your appointment was cancelled",
	"booking_duration":                    "{minutes} min",
	"email_contact_subject":               "New contact from {name}",
	"email_contact_name":                  "Name",
	"email_contact_email":                 "Email",
	"email_contact_company":               "Company",
	"email_contact_phone":                 "Phone",
	"email_contact_message":               "Message",
	"email_test_subject":                  "Test email from {site}",
	"email_test_intro":                    "This is a test email sent from your site's admin panel.",
	"email_test_success":                  "If you received it, email delivery works.",
	"email_contact_confirmation_subject":  "We received your message",
	"email_contact_confirmation_intro":    "Thank you for your message. We will get back to you soon.",
}

// LanguageDefaults are built-in translations of some email strings, used
// before the stored ui_strings of that language (an owner's translation
// wins) and after those of the languages it falls back to.
var LanguageDefaults = map[string]map[string]string{
	"mk": {
		"email_contact_confirmation_subject": "Ја добивме вашата порака",
		"email_contact_confirmation_intro":   "Ви благодариме за пораката. Ќе ви одговориме наскоро.",
	},
}

//go:embed templates/*.html
var files embed.FS

// templates holds one set per email, each parsed with the layout.
var templates = map[string]*template.Template{}

func init() {
	for _, name := range []string{"contact", "contact_confirmation", "test"} {
		templates[name] = template.Must(template.New(name).ParseFS(files, "templates/layout.html", "templates/"+name+".html"))
	}
	templates["order"] = template.Must(template.New("order").ParseFS(files,
		"templates/layout.html", "templates/appointment.html", "templates/order.html"))
	templates["appointment_change"] = template.Must(template.New("appointment_change").ParseFS(files,
		"templates/layout.html", "templates/appointment.html", "templates/appointment_change.html"))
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
		for k, v := range LanguageDefaults[l] {
			out[k] = v
		}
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
	Title       string
	Qty         int
	Total       string
	Appointment *appointmentRow
}

// appointmentRow is what templates/appointment.html is executed with: a
// booking line's appointment, every part already formatted.
type appointmentRow struct {
	Label, Date, Time, Zone, Duration, With string
}

type contactRow struct{ Label, Value string }

// orderData is what templates/order.html is executed with.
type orderData struct {
	T                    map[string]string
	Subject, Intro       string
	Instructions         string
	Lines                []orderLine
	Ships                bool
	Shipping, Total, VAT string
	Payment              string
	Address              []string
	Contact              []contactRow
	Note                 string
}

// Render returns the subject and HTML body of one order email kind for the
// order. people maps a calendar id to its person's name in the email's
// language (nil or a missing id: no name). The template escapes every value
// in the body; the subject is plain text. An unknown kind gives empty
// strings.
func Render(kind string, o Order, s map[string]string, people map[int64]string) (subj, body string, err error) {
	t := texts(s)
	number := strconv.FormatInt(o.Number, 10)
	vars := map[string]string{"number": number}
	money := func(minor int64) string { return FormatMoney(minor, o.Currency) }

	var subjectKey, introKey string
	showPayment := false
	switch kind {
	case KindConfirmation:
		subjectKey, introKey, showPayment = "email_order_confirmed_subject", "email_order_confirmed_intro", true
	case KindOwner:
		subjectKey, showPayment = "email_owner_new_order_subject", true
	case KindShipped:
		subjectKey, introKey = "email_order_shipped_subject", "email_order_shipped_intro"
	case KindCancelled:
		subjectKey, introKey = "email_order_cancelled_subject", "email_order_cancelled_intro"
	case KindReceived:
		subjectKey, introKey, showPayment = "email_order_received_subject", "email_order_received_intro", true
	case KindBookingConfirmed:
		subjectKey, showPayment = "email_booking_confirmed_subject", true
	case KindUnpaid:
		subjectKey, introKey = "email_order_unpaid_subject", "email_order_unpaid_intro"
	case KindPaymentReview:
		subjectKey, showPayment = "email_owner_payment_review_subject", true
	default:
		return "", "", nil
	}
	d := orderData{
		T:        t,
		Subject:  subject(t[subjectKey], vars),
		Ships:    ships(o),
		Shipping: money(o.Shipping),
		Total:    money(o.Total),
		VAT:      money(o.VATTotal),
	}
	if showPayment {
		switch o.PaymentMethod {
		case commerce.PaymentCOD:
			d.Payment = t["email_payment_cod"]
		case commerce.PaymentBankTransfer:
			d.Payment = t["email_payment_bank_transfer"]
		}
	}
	if introKey != "" {
		intro := strings.ReplaceAll(t[introKey], "{number}", number)
		if kind == KindReceived {
			if payBy := formatPayBy(o); payBy != "" {
				intro = strings.ReplaceAll(intro, "{pay_by}", payBy)
			} else {
				intro = dropSentence(intro, "{pay_by}")
			}
			d.Instructions = t["checkout_bank_transfer_instructions"]
		}
		d.Intro = intro
	}
	for _, l := range o.Lines {
		line := orderLine{Title: l.Title, Qty: l.Qty, Total: money(l.LineTotalMinor)}
		if l.Appointment != nil {
			line.Appointment = appointment(*l.Appointment, t, people)
		}
		d.Lines = append(d.Lines, line)
	}
	owner := ForOwner(kind)
	if d.Ships {
		addr := []string{o.Buyer.Name, o.Address.Line1, o.Address.Line2,
			strings.TrimSpace(o.Address.PostalCode + " " + o.Address.City), o.Address.Country}
		if owner {
			// The owner needs the buyer's contact details.
			addr = append(addr, o.Buyer.Email, o.Buyer.Phone)
		}
		for _, part := range addr {
			if part != "" {
				d.Address = append(d.Address, part)
			}
		}
	} else if owner {
		// Nothing is shipped: the owner still needs to reach the buyer.
		for _, r := range []contactRow{
			{t["email_contact_name"], o.Buyer.Name},
			{t["email_contact_email"], o.Buyer.Email},
			{t["email_contact_phone"], o.Buyer.Phone},
		} {
			if r.Value != "" {
				d.Contact = append(d.Contact, r)
			}
		}
	}
	if owner {
		d.Note = o.Note
	}
	body, err = render("order", d)
	if err != nil {
		return "", "", err
	}
	return d.Subject, body, nil
}

// appointmentChangeData is what templates/appointment_change.html is
// executed with.
type appointmentChangeData struct {
	Subject     string
	Title       string
	Appointment *appointmentRow
}

// RenderAppointment returns the subject and HTML body of an appointment
// email kind (KindAppointmentMoved, KindAppointmentCancelled) about
// appointment a of order o, showing a as it is now. people is as for
// Render. An unknown kind gives empty strings.
func RenderAppointment(kind string, o Order, a OrderAppointment, s map[string]string, people map[int64]string) (subj, body string, err error) {
	t := texts(s)
	var subjectKey string
	switch kind {
	case KindAppointmentMoved:
		subjectKey = "email_appointment_moved_subject"
	case KindAppointmentCancelled:
		subjectKey = "email_appointment_cancelled_subject"
	default:
		return "", "", nil
	}
	d := appointmentChangeData{
		Subject:     subject(t[subjectKey], map[string]string{"number": strconv.FormatInt(o.Number, 10)}),
		Appointment: appointment(a, t, people),
	}
	for _, l := range o.Lines {
		if l.Appointment != nil && l.Appointment.ID == a.ID {
			d.Title = l.Title
		}
	}
	body, err = render("appointment_change", d)
	if err != nil {
		return "", "", err
	}
	return d.Subject, body, nil
}

// ships reports whether the order has something to ship: a line that is not
// a booking line (or, for an order without lines, as before bookings).
func ships(o Order) bool {
	if o.NeedsShipping || len(o.Lines) == 0 {
		return true
	}
	for _, l := range o.Lines {
		if l.Appointment == nil {
			return true
		}
	}
	return false
}

// appointmentZone is the zone an appointment is shown in: the buyer's, else
// the calendar's, else UTC.
func appointmentZone(a OrderAppointment) *time.Location {
	for _, name := range []string{a.BuyerTZ, a.CalendarTZ} {
		if name == "" {
			continue
		}
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	return time.UTC
}

// The date and time formats are built by hand, so they never depend on the
// system's locale data: "15.12.2026" and "13:30".
func formatDate(t time.Time) string {
	return fmt.Sprintf("%02d.%02d.%04d", t.Day(), int(t.Month()), t.Year())
}

func formatClock(t time.Time) string {
	return fmt.Sprintf("%02d:%02d", t.Hour(), t.Minute())
}

// appointment formats a booking line's appointment row; nil when its start
// is unreadable.
func appointment(a OrderAppointment, t map[string]string, people map[int64]string) *appointmentRow {
	start, err := time.Parse(time.RFC3339, a.Start)
	if err != nil {
		return nil
	}
	end, err := time.Parse(time.RFC3339, a.End)
	if err != nil {
		end = start.Add(time.Duration(a.DurationMin) * time.Minute)
	}
	loc := appointmentZone(a)
	start, end = start.In(loc), end.In(loc)
	row := &appointmentRow{
		Label: t["email_appointment"],
		Date:  formatDate(start),
		Time:  formatClock(start) + "–" + formatClock(end),
		Zone:  loc.String(),
	}
	if a.DurationMin > 0 {
		row.Duration = strings.ReplaceAll(t["booking_duration"], "{minutes}", strconv.Itoa(a.DurationMin))
	}
	if name := people[a.CalendarID]; name != "" {
		row.With = strings.ReplaceAll(t["email_appointment_with"], "{name}", name)
	}
	return row
}

// formatPayBy is the earliest pay-by time among the order's appointments,
// in that appointment's zone: "14.12.2026 10:00 (Europe/Skopje)"; "" when
// no appointment has one.
func formatPayBy(o Order) string {
	var best time.Time
	var bestLoc *time.Location
	for _, l := range o.Lines {
		a := l.Appointment
		if a == nil || a.PayBy == nil {
			continue
		}
		p, err := time.Parse(time.RFC3339, *a.PayBy)
		if err != nil {
			continue
		}
		if bestLoc == nil || p.Before(best) {
			best, bestLoc = p, appointmentZone(*a)
		}
	}
	if bestLoc == nil {
		return ""
	}
	at := best.In(bestLoc)
	return formatDate(at) + " " + formatClock(at) + " (" + bestLoc.String() + ")"
}

// dropSentence removes the sentences of text that contain placeholder. A
// sentence ends at ".", "!" or "?" followed by a space or the end.
func dropSentence(text, placeholder string) string {
	var kept []string
	rest := text
	for rest != "" {
		cut := len(rest)
		for i := 0; i < len(rest); i++ {
			if c := rest[i]; (c == '.' || c == '!' || c == '?') && (i+1 == len(rest) || rest[i+1] == ' ') {
				cut = i + 1
				break
			}
		}
		if sentence := strings.TrimSpace(rest[:cut]); sentence != "" && !strings.Contains(sentence, placeholder) {
			kept = append(kept, sentence)
		}
		rest = rest[cut:]
	}
	return strings.Join(kept, " ")
}

// Contact is a contact form message.
type Contact struct {
	Name, Email, Company, Phone, Message string
}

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

// contactConfirmationData is what templates/contact_confirmation.html is
// executed with. It holds nothing the visitor typed.
type contactConfirmationData struct {
	T       map[string]string
	Subject string
}

// RenderContactConfirmation returns the subject and HTML body of the
// confirmation a visitor gets for their contact form message. It holds only
// the owner's texts and the site name (site, for the subject's {site}),
// never anything the visitor sent: the form must not relay their words to
// the address they typed. A {name} left in a stored subject is dropped.
func RenderContactConfirmation(site string, s map[string]string) (subj, body string, err error) {
	t := texts(s)
	d := contactConfirmationData{
		T:       t,
		Subject: subject(t["email_contact_confirmation_subject"], map[string]string{"site": site, "name": ""}),
	}
	body, err = render("contact_confirmation", d)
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
