package emails

import (
	"html"
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"folio/internal/commerce"
)

func mustRender(t *testing.T, kind string, o Order, s map[string]string) (string, string) {
	t.Helper()
	subj, body, err := Render(kind, o, s, nil)
	if err != nil {
		t.Fatalf("Render(%s): %v", kind, err)
	}
	return subj, body
}

func TestFormatMoney(t *testing.T) {
	cases := []struct {
		minor int64
		cur   string
		want  string
	}{
		{120000, "MKD", "1,200 MKD"},
		{120050, "MKD", "1,200.50 MKD"},
		{5, "MKD", "0.05 MKD"},
		{0, "EUR", "0 EUR"},
		{123456789, "EUR", "1,234,567.89 EUR"},
		{-120050, "MKD", "-1,200.50 MKD"},
	}
	for _, c := range cases {
		if got := FormatMoney(c.minor, c.cur); got != c.want {
			t.Errorf("FormatMoney(%d, %s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
}

func sampleOrder() Order {
	o := Order{
		Number: 1002, Lang: "en", Currency: "MKD", PaymentMethod: "cod", Status: "awaiting_fulfillment",
		Shipping: 15000, VATTotal: 20000, Total: 255000,
		Note: "ring <twice>",
	}
	o.Buyer.Name = "<b>&"
	o.Buyer.Email = "buyer@example.com"
	o.Buyer.Phone = "+389 70 000 000"
	o.Address.Line1 = "Main St 1 <x>"
	o.Address.City = "Skopje"
	o.Address.PostalCode = "1000"
	o.Address.Country = "MK"
	o.Lines = []OrderLine{{Title: "Chair & <Table>", Qty: 2, LineTotalMinor: 240000}}
	return o
}

func TestRender_EscapesBuyerText(t *testing.T) {
	for _, kind := range []string{KindConfirmation, KindOwner, KindShipped, KindCancelled} {
		t.Run(kind, func(t *testing.T) {
			_, html := mustRender(t, kind, sampleOrder(), Strings("en", "en", nil))
			for _, raw := range []string{"<b>&", "<Table>", "<x>", "<twice>"} {
				if strings.Contains(html, raw) {
					t.Errorf("unescaped %q in body", raw)
				}
			}
			if !strings.Contains(html, "&lt;Table&gt;") || !strings.Contains(html, "&lt;x&gt;") {
				t.Errorf("escaped line title / address missing:\n%s", html)
			}
			if kind == KindConfirmation || kind == KindOwner {
				if !strings.Contains(html, "&lt;b&gt;&amp;") {
					t.Errorf("escaped buyer name missing:\n%s", html)
				}
			}
		})
	}
}

func TestRender_SubjectsAndBody(t *testing.T) {
	s := Strings("en", "en", nil)
	want := map[string]string{
		KindConfirmation: "Order #1002 confirmed",
		KindOwner:        "New order #1002",
		KindShipped:      "Your order #1002 has shipped",
		KindCancelled:    "Order #1002 cancelled",
	}
	for kind, subj := range want {
		got, html := mustRender(t, kind, sampleOrder(), s)
		if got != subj {
			t.Errorf("%s subject = %q, want %q", kind, got, subj)
		}
		for _, part := range []string{"2,400 MKD", "150 MKD", "2,550 MKD", "200 MKD", "incl. VAT", "Shipping address", "Skopje"} {
			if !strings.Contains(html, part) {
				t.Errorf("%s body lacks %q", kind, part)
			}
		}
	}
	_, owner := mustRender(t, KindOwner, sampleOrder(), s)
	// html/template writes "+" as "&#43;"; compare the text a mail client shows.
	for _, part := range []string{"buyer@example.com", "+389 70 000 000", "Payment: cash on delivery", "ring <twice>"} {
		if !strings.Contains(html.UnescapeString(owner), part) {
			t.Errorf("owner body lacks %q", part)
		}
	}
	_, conf := mustRender(t, KindConfirmation, sampleOrder(), s)
	if !strings.Contains(conf, "Thank you for your order.") {
		t.Errorf("confirmation lacks intro")
	}
}

func TestStrings_MergesOverEnglish(t *testing.T) {
	stored := map[string]map[string]string{
		"en": {"email_total": "Grand total"},
		"mk": {"email_order_confirmed_subject": "Нарачка #{number} потврдена", "email_items": ""},
	}
	s := Strings("mk", "en", stored)
	if s["email_order_confirmed_subject"] != "Нарачка #{number} потврдена" {
		t.Errorf("mk subject not used: %q", s["email_order_confirmed_subject"])
	}
	if s["email_total"] != "Grand total" {
		t.Errorf("stored en fallback not used: %q", s["email_total"])
	}
	if s["email_items"] != "Items" {
		t.Errorf("empty mk value should fall back: %q", s["email_items"])
	}
}

func TestStrings_FallsBackToDefaultLanguage(t *testing.T) {
	stored := map[string]map[string]string{
		"en": {"email_total": "Grand total"},
		"mk": {"email_total": "Вкупно", "email_items": "Производи"},
		"sq": {"email_items": "Artikujt"},
	}
	s := Strings("sq", "mk", stored)
	if s["email_items"] != "Artikujt" {
		t.Errorf("sq value not used: %q", s["email_items"])
	}
	if s["email_total"] != "Вкупно" {
		t.Errorf("default language (mk) fallback not used: %q", s["email_total"])
	}
	if s["email_shipping"] != "Shipping" {
		t.Errorf("built-in fallback not used: %q", s["email_shipping"])
	}
	if got := Strings("mk", "mk", stored)["email_total"]; got != "Вкупно" {
		t.Errorf("default language itself: %q", got)
	}
}

func TestRender_OnlyOwnerGetsNoteAndContact(t *testing.T) {
	s := Strings("en", "en", nil)
	for _, kind := range []string{KindConfirmation, KindShipped, KindCancelled} {
		_, body := mustRender(t, kind, sampleOrder(), s)
		for _, part := range []string{"buyer@example.com", "twice"} {
			if strings.Contains(body, part) {
				t.Errorf("%s body shows %q", kind, part)
			}
		}
	}
	_, shipped := mustRender(t, KindShipped, sampleOrder(), s)
	if strings.Contains(shipped, "cash on delivery") {
		t.Errorf("shipped body shows the payment note")
	}
}

func TestRender_UnknownKind(t *testing.T) {
	if subj, body, err := Render("nope", sampleOrder(), nil, nil); subj != "" || body != "" || err != nil {
		t.Errorf("unknown kind: %q %q %v", subj, body, err)
	}
}

func TestRender_SubjectIsOneLine(t *testing.T) {
	s := Strings("en", "en", nil)
	s["email_order_shipped_subject"] = "Order\r\n  #{number}\nshipped"
	subj, body := mustRender(t, KindShipped, sampleOrder(), s)
	if subj != "Order #1002 shipped" {
		t.Errorf("subject = %q", subj)
	}
	if !strings.Contains(body, "<h2>Order #1002 shipped</h2>") {
		t.Errorf("heading missing:\n%s", body)
	}
}

func TestRender_TranslatedStrings(t *testing.T) {
	stored := map[string]map[string]string{"mk": {"email_items": "Производи <нови>", "email_total": "Вкупно"}}
	_, body := mustRender(t, KindConfirmation, sampleOrder(), Strings("mk", "mk", stored))
	for _, part := range []string{"Производи &lt;нови&gt;", "Вкупно", "Shipping address"} {
		if !strings.Contains(body, part) {
			t.Errorf("body lacks %q:\n%s", part, body)
		}
	}
}

func TestRenderContact(t *testing.T) {
	subj, body, err := RenderContact(Contact{
		Name: "Ana <script>", Email: "ana@example.com", Message: "Hi & <b>bye</b>\nline two",
	}, Strings("en", "en", nil))
	if err != nil {
		t.Fatal(err)
	}
	if subj != "New contact from Ana <script>" {
		t.Errorf("subject = %q", subj)
	}
	for _, raw := range []string{"<script>", "<b>bye"} {
		if strings.Contains(body, raw) {
			t.Errorf("unescaped %q in body:\n%s", raw, body)
		}
	}
	for _, part := range []string{"Ana &lt;script&gt;", "ana@example.com", "Hi &amp; &lt;b&gt;bye&lt;/b&gt;", ">Message<"} {
		if !strings.Contains(body, part) {
			t.Errorf("body lacks %q:\n%s", part, body)
		}
	}
	// Empty optional fields are left out.
	if strings.Contains(body, "Company") || strings.Contains(body, "Phone") {
		t.Errorf("empty rows shown:\n%s", body)
	}
	mk := map[string]map[string]string{"mk": {"email_contact_subject": "Нова порака од {name}", "email_contact_message": "Порака"}}
	subj, body, _ = RenderContact(Contact{Name: "Ана", Message: "x"}, Strings("mk", "mk", mk))
	if subj != "Нова порака од Ана" || !strings.Contains(body, "Порака") {
		t.Errorf("mk contact: %q\n%s", subj, body)
	}
}

func TestRenderTest(t *testing.T) {
	subj, body, err := RenderTest("My <Shop>", Strings("en", "en", nil))
	if err != nil {
		t.Fatal(err)
	}
	if subj != "Test email from My <Shop>" {
		t.Errorf("subject = %q", subj)
	}
	if !strings.Contains(body, "email delivery works") {
		t.Errorf("body:\n%s", body)
	}
}

// Every string a template prints must have an English default: a key the
// map lacks would print nothing.
func TestTemplates_UseKnownStrings(t *testing.T) {
	re := regexp.MustCompile(`\.T\.(\w+)`)
	err := fs.WalkDir(files, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(files, path)
		if err != nil {
			return err
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if _, ok := Defaults[m[1]]; !ok {
				t.Errorf("%s uses %q, which has no default", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func bookingOrder() Order {
	o := sampleOrder()
	o.PaymentMethod = PaymentBankTransfer
	o.Shipping = 0
	o.Address = commerce.Address{}
	payBy := "2026-12-14T09:00:00Z"
	o.Lines = []OrderLine{{Title: "Therapy <50>", Qty: 1, LineTotalMinor: 150000, Appointment: &OrderAppointment{
		ID: 9, CalendarID: 5, Start: "2026-12-15T12:30:00Z", End: "2026-12-15T13:00:00Z",
		CalendarTZ: "Europe/Berlin", BuyerTZ: "Europe/Skopje", DurationMin: 30, PayBy: &payBy,
	}}}
	return o
}

func TestRender_AppointmentRows(t *testing.T) {
	s := Strings("en", "en", nil)
	subj, body := mustRenderWith(t, KindBookingConfirmed, bookingOrder(), s, map[int64]string{5: "Therapist A"})
	if subj != "Booking #1002 confirmed" {
		t.Errorf("subject = %q", subj)
	}
	text := html.UnescapeString(body)
	for _, part := range []string{"Therapy <50>", "Appointment", "15.12.2026", "13:30–14:00", "Europe/Skopje", "30 min", "with Therapist A", "Payment: bank transfer"} {
		if !strings.Contains(text, part) {
			t.Errorf("body lacks %q:\n%s", part, body)
		}
	}
	// A booking-only order is not shipped.
	for _, part := range []string{"Shipping address", ">Shipping<"} {
		if strings.Contains(body, part) {
			t.Errorf("booking-only body shows %q:\n%s", part, body)
		}
	}

	// Without a buyer zone the calendar's zone is used; without a name
	// there is no "with".
	o := bookingOrder()
	o.Lines[0].Appointment.BuyerTZ = ""
	_, body = mustRenderWith(t, KindBookingConfirmed, o, s, nil)
	text = html.UnescapeString(body)
	if !strings.Contains(text, "13:30–14:00") || !strings.Contains(text, "Europe/Berlin") || strings.Contains(text, "with ") {
		t.Errorf("calendar zone fallback:\n%s", body)
	}
}

func TestRender_BankTransferReceived(t *testing.T) {
	s := Strings("en", "en", nil)
	s["checkout_bank_transfer_instructions"] = "IBAN MK07 <300>"
	subj, body := mustRenderWith(t, KindReceived, bookingOrder(), s, nil)
	if subj != "Order #1002 received" {
		t.Errorf("subject = %q", subj)
	}
	text := html.UnescapeString(body)
	for _, part := range []string{"Thank you. Your order is reserved until 14.12.2026 10:00 (Europe/Skopje). Please pay by bank transfer:", "IBAN MK07 <300>"} {
		if !strings.Contains(text, part) {
			t.Errorf("body lacks %q:\n%s", part, body)
		}
	}

	// No appointment, no pay-by: the sentence with {pay_by} is left out.
	o := sampleOrder()
	o.PaymentMethod = PaymentBankTransfer
	_, body = mustRenderWith(t, KindReceived, o, s, nil)
	text = html.UnescapeString(body)
	if !strings.Contains(text, "Thank you. Please pay by bank transfer:") || strings.Contains(text, "{pay_by}") {
		t.Errorf("no pay-by intro:\n%s", body)
	}
}

func TestRender_UnpaidAndPaymentReview(t *testing.T) {
	s := Strings("en", "en", nil)
	subj, body := mustRenderWith(t, KindUnpaid, bookingOrder(), s, nil)
	if subj != "Order #1002 cancelled — not paid" || !strings.Contains(body, "We did not receive payment in time") {
		t.Errorf("unpaid: %q\n%s", subj, body)
	}
	subj, body = mustRenderWith(t, KindPaymentReview, bookingOrder(), s, nil)
	if subj != "Late payment on cancelled order #1002" || !strings.Contains(body, "buyer@example.com") {
		t.Errorf("payment review: %q\n%s", subj, body)
	}
}

// The owner of a booking-only order gets the buyer's contact details even
// though there is no shipping address.
func TestRender_OwnerBookingContact(t *testing.T) {
	_, body := mustRenderWith(t, KindOwner, bookingOrder(), Strings("en", "en", nil), nil)
	text := html.UnescapeString(body)
	for _, part := range []string{"buyer@example.com", "+389 70 000 000", "Payment: bank transfer"} {
		if !strings.Contains(text, part) {
			t.Errorf("owner body lacks %q:\n%s", part, body)
		}
	}
}

func mustRenderWith(t *testing.T, kind string, o Order, s map[string]string, people map[int64]string) (string, string) {
	t.Helper()
	subj, body, err := Render(kind, o, s, people)
	if err != nil {
		t.Fatalf("Render(%s): %v", kind, err)
	}
	return subj, body
}

func TestRenderContactConfirmation(t *testing.T) {
	subj, body, err := RenderContactConfirmation("My <Site>", Contact{
		Name: "Ana", Email: "ana@example.com", Message: "Hi & <b>bye</b>\nline two",
	}, Strings("en", "en", nil))
	if err != nil {
		t.Fatal(err)
	}
	if subj != "We received your message" {
		t.Errorf("subject = %q", subj)
	}
	if strings.Contains(body, "<b>bye") {
		t.Errorf("unescaped message in body:\n%s", body)
	}
	for _, part := range []string{"Thank you for your message", "Hi &amp; &lt;b&gt;bye&lt;/b&gt;"} {
		if !strings.Contains(body, part) {
			t.Errorf("body lacks %q:\n%s", part, body)
		}
	}
	// {site} in a translated subject is the site name.
	stored := map[string]map[string]string{"en": {"email_contact_confirmation_subject": "Thanks from {site}"}}
	if subj, _, _ := RenderContactConfirmation("Radost", Contact{Message: "x"}, Strings("en", "en", stored)); subj != "Thanks from Radost" {
		t.Errorf("subject with {site} = %q", subj)
	}
}

// Macedonian has built-in confirmation texts; stored ones win over them.
func TestStrings_BuiltInLanguageDefaults(t *testing.T) {
	mk := Strings("mk", "en", nil)
	if mk["email_contact_confirmation_subject"] != "Ја добивме вашата порака" {
		t.Errorf("mk subject = %q", mk["email_contact_confirmation_subject"])
	}
	if mk["email_total"] != "Total" {
		t.Errorf("keys without mk default stay English: %q", mk["email_total"])
	}
	if en := Strings("en", "mk", nil); en["email_contact_confirmation_subject"] != "We received your message" {
		t.Errorf("en visitor on mk site = %q", en["email_contact_confirmation_subject"])
	}
	stored := map[string]map[string]string{"mk": {"email_contact_confirmation_subject": "Благодариме"}}
	if got := Strings("mk", "mk", stored)["email_contact_confirmation_subject"]; got != "Благодариме" {
		t.Errorf("stored mk = %q", got)
	}
	// A seeded English value doesn't hide the mk default.
	seeded := map[string]map[string]string{"en": {"email_contact_confirmation_subject": "We received your message"}}
	if got := Strings("mk", "en", seeded)["email_contact_confirmation_subject"]; got != "Ја добивме вашата порака" {
		t.Errorf("mk over seeded en = %q", got)
	}
	for lang, m := range LanguageDefaults {
		for k := range m {
			if _, ok := Defaults[k]; !ok {
				t.Errorf("LanguageDefaults[%q] has %q, which has no English default", lang, k)
			}
		}
	}
}
