package payments

import (
	"crypto/sha512"
	"encoding/base64"
	"net/url"
	"testing"
)

func halkSettings(mode Mode) Settings {
	return Settings{Provider: "halk", Mode: mode, MerchantID: "merchant", MerchantName: "Shop"}
}

func halkCheckout(cur string) Checkout {
	co := testCheckout()
	co.Currency = cur
	co.AmountMinor = 12345
	return co
}

func TestHalkHashVer3(t *testing.T) {
	values := url.Values{"amount": {"95.93"}, "BillToCompany": {"компанија"}, "clientId": {"123"}, "Instalment": {""}, "oid": {`ORDER\|`}, "encoding": {"utf-8"}, "HASH": {"ignored"}}
	sum := sha512.Sum512([]byte("95.93|компанија|123||ORDER\\\\\\||KEY\\|\\\\"))
	got, err := halkHashVer3(values, `KEY|\`)
	if err != nil || got != base64.StdEncoding.EncodeToString(sum[:]) {
		t.Fatalf("hash %q: %v", got, err)
	}
	for _, bad := range []url.Values{{"oid": {"a", "b"}}, {"oid": {"a"}, "OID": {"b"}}, {"storeKey": {"leak"}}} {
		if _, err := halkHashVer3(bad, "key"); err == nil {
			t.Fatal("accepted ambiguous/secret field")
		}
	}
}

func TestHalkCheckoutFields(t *testing.T) {
	sec := Secret{"store_key": "private-key"}
	form, err := Halk{}.BuildCheckout(halkSettings(ModeTest), sec, halkCheckout("MKD"))
	if err != nil {
		t.Fatal(err)
	}
	if form.URL != halkSandboxURL {
		t.Fatalf("url = %q", form.URL)
	}
	for k, want := range map[string]string{"storetype": "3d_pay_hosting", "trantype": "Auth", "currency": "807",
		"hashAlgorithm": "ver3", "refreshtime": "5", "amount": "123.45", "oid": "A1B2C3", "clientid": "merchant"} {
		if form.Fields[k] != want {
			t.Fatalf("%s = %q, want %q", k, form.Fields[k], want)
		}
	}
	if form.Fields["rnd"] == "" {
		t.Fatal("rnd empty")
	}
	for _, v := range form.Fields {
		if v == "private-key" {
			t.Fatal("secret exposed")
		}
	}
	in := url.Values{}
	for k, v := range form.Fields {
		in.Set(k, v)
	}
	if h, err := halkHashVer3(in, "private-key"); err != nil || h != form.Fields["hash"] {
		t.Fatalf("hash does not verify: %v", err)
	}
	for cur, num := range map[string]string{"EUR": "978", "USD": "840"} {
		f, err := Halk{}.BuildCheckout(halkSettings(ModeTest), sec, halkCheckout(cur))
		if err != nil || f.Fields["currency"] != num {
			t.Fatalf("%s: %v %q", cur, err, f.Fields["currency"])
		}
	}
	if _, err := (Halk{}).BuildCheckout(halkSettings(ModeTest), sec, halkCheckout("GBP")); err == nil {
		t.Fatal("accepted GBP")
	}
}

func TestHalkValidateSettings(t *testing.T) {
	if err := (Halk{}).ValidateSettings(halkSettings(ModeProd)); err != nil {
		t.Fatalf("prod uses the default gate: %v", err)
	}
	s := halkSettings(ModeProd)
	s.CheckoutURL = "https://bank.example/fim/est3Dgate"
	if err := (Halk{}).ValidateSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := (Halk{}).ValidateSettings(halkSettings("")); err == nil {
		t.Fatal("empty mode must fail")
	}
}

// halkSigned builds a bank return signed with key.
func halkSigned(t *testing.T, key string, extra map[string]string) url.Values {
	t.Helper()
	v := url.Values{"clientid": {"merchant"}, "storetype": {"3d_pay_hosting"}, "trantype": {"Auth"},
		"amount": {"123.45"}, "currency": {"807"}, "oid": {"A1B2C3"}, "ReturnOid": {"A1B2C3"}}
	for k, val := range extra {
		v.Set(k, val)
	}
	h, err := halkHashVer3(v, key)
	if err != nil {
		t.Fatal(err)
	}
	v.Set("HASH", h)
	return v
}

func TestHalkVerify(t *testing.T) {
	sec := Secret{"store_key": "k"}
	for _, mode := range []Mode{ModeTest, ModeProd} {
		s := halkSettings(mode)
		s.CheckoutURL = "https://bank.example/fim/est3Dgate"
		ok := halkSigned(t, "k", map[string]string{"Response": "Approved", "ProcReturnCode": "00", "mdStatus": "1", "TransId": "T1"})
		r, err := Halk{}.VerifyCallback(s, sec, ok, ChannelBrowser)
		if err != nil || r.Status != StatusSuccess || r.AmountMinor != 12345 || r.Currency != "MKD" || r.Reference != "A1B2C3" || r.BankRef != "T1" {
			t.Fatalf("%s success: %+v %v", mode, r, err)
		}
		bad := halkSigned(t, "k", map[string]string{"Response": "Declined", "ProcReturnCode": "05", "mdStatus": "1"})
		r, err = Halk{}.VerifyCallback(s, sec, bad, ChannelBrowser)
		if err != nil || r.Status != StatusFailed {
			t.Fatalf("%s declined: %+v %v", mode, r, err)
		}
		un := halkSigned(t, "k", map[string]string{"mdStatus": "0"})
		r, err = Halk{}.VerifyCallback(s, sec, un, ChannelBrowser)
		if err != nil || r.Status != StatusUnresolved {
			t.Fatalf("%s unresolved: %+v %v", mode, r, err)
		}
	}
	s := halkSettings(ModeTest)
	good := map[string]string{"Response": "Approved", "ProcReturnCode": "00", "mdStatus": "1", "TransId": "T1"}
	if _, err := (Halk{}).VerifyCallback(s, Secret{"store_key": "other"}, halkSigned(t, "k", good), ChannelBrowser); err == nil {
		t.Fatal("accepted wrong key")
	}
	if _, err := (Halk{}).VerifyCallback(halkSettings(""), sec, halkSigned(t, "k", good), ChannelBrowser); err == nil {
		t.Fatal("accepted empty mode")
	}
	// Amount/currency tampering breaks the hash; unknown currency is rejected even if signed.
	if _, err := (Halk{}).VerifyCallback(s, sec, halkSigned(t, "k", map[string]string{"currency": "826"}), ChannelBrowser); err == nil {
		t.Fatal("accepted unknown currency")
	}
	tampered := halkSigned(t, "k", good)
	tampered.Set("amount", "1.00")
	if _, err := (Halk{}).VerifyCallback(s, sec, tampered, ChannelBrowser); err == nil {
		t.Fatal("accepted tampered amount")
	}
	r, err := Halk{}.VerifyCallback(s, sec, halkSigned(t, "k", map[string]string{"currency": "978", "Response": "Approved", "ProcReturnCode": "00", "mdStatus": "1", "TransId": "T1"}), ChannelBrowser)
	if err != nil || r.Currency != "EUR" {
		t.Fatalf("eur: %+v %v", r, err)
	}
}

func TestHalkVerify_RejectsDuplicateAndCaseVariantParams(t *testing.T) {
	sec := Secret{"store_key": "k"}
	s := halkSettings(ModeTest)
	good := map[string]string{"Response": "Approved", "ProcReturnCode": "00", "mdStatus": "1", "TransId": "T1"}
	dup := halkSigned(t, "k", good)
	dup["oid"] = []string{"A1B2C3", "Z9"}
	if _, err := (Halk{}).VerifyCallback(s, sec, dup, ChannelBrowser); err == nil {
		t.Fatal("accepted duplicate param")
	}
	cv := halkSigned(t, "k", good)
	cv.Set("OID", "Z9")
	if _, err := (Halk{}).VerifyCallback(s, sec, cv, ChannelBrowser); err == nil {
		t.Fatal("accepted case-variant param")
	}
}

func TestHalkMockRoundTrip(t *testing.T) {
	s := halkSettings(ModeMock)
	form, err := Halk{}.BuildCheckout(s, nil, halkCheckout("MKD"))
	if err != nil {
		t.Fatal(err)
	}
	if form.URL != MockURL {
		t.Fatalf("url = %q", form.URL)
	}
	if ref, err := (Halk{}).FormReference(form.Fields); err != nil || ref != "A1B2C3" {
		t.Fatalf("FormReference = %q, %v", ref, err)
	}
	if _, err := (Halk{}).FormReference(map[string]string{}); err == nil {
		t.Fatal("empty form must have no reference")
	}
	v, err := Halk{}.MockReturn(s, nil, form, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Halk{}.VerifyCallback(s, nil, v, ChannelBrowser)
	if err != nil || r.Status != StatusSuccess || r.AmountMinor != 12345 || r.Currency != "MKD" || r.Reference != "A1B2C3" || r.BankRef != "MOCKA1B2C3" {
		t.Fatalf("result = %+v %v", r, err)
	}
	v, _ = Halk{}.MockReturn(s, nil, form, false)
	r, err = Halk{}.VerifyCallback(s, nil, v, ChannelBrowser)
	if err != nil || r.Status != StatusFailed {
		t.Fatalf("declined: %+v %v", r, err)
	}
	if _, err := (Halk{}).MockReturn(halkSettings(ModeTest), nil, form, true); err == nil {
		t.Fatal("mock outside mock mode")
	}
}

func TestHalkRegistered(t *testing.T) {
	p, ok := Get("halk")
	if !ok || p.ID() != "halk" {
		t.Fatal("halk not registered")
	}
}
