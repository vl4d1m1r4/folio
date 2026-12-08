package shopmail

import (
	"strings"
	"testing"
)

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
			_, html := Render(kind, sampleOrder(), Strings("en", "en", nil))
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
		got, html := Render(kind, sampleOrder(), s)
		if got != subj {
			t.Errorf("%s subject = %q, want %q", kind, got, subj)
		}
		for _, part := range []string{"2,400 MKD", "150 MKD", "2,550 MKD", "200 MKD", "incl. VAT", "Shipping address", "Skopje"} {
			if !strings.Contains(html, part) {
				t.Errorf("%s body lacks %q", kind, part)
			}
		}
	}
	_, owner := Render(KindOwner, sampleOrder(), s)
	for _, part := range []string{"buyer@example.com", "+389 70 000 000", "Payment: cash on delivery", "ring &lt;twice&gt;"} {
		if !strings.Contains(owner, part) {
			t.Errorf("owner body lacks %q", part)
		}
	}
	_, conf := Render(KindConfirmation, sampleOrder(), s)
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
