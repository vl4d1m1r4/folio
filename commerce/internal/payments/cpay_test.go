package payments

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestBuildChecksumMatchesMerchantRedirectCode(t *testing.T) {
	entries := []entry{
		{"AmountToPay", "1300"},
		{"PayToMerchant", "1000002800"},
		{"MerchantName", "HILI DEV DOO"},
		{"AmountCurrency", "MKD"},
		{"Details1", "Invoice 1000"},
		{"Details2", "123456789"},
		{"PaymentOKURL", "http://merchantOKurl.com"},
		{"PaymentFailURL", "http://merchantFailurl.com"},
		{"FirstName", "Dejan"},
		{"LastName", "Pavlovic"},
		{"Address", "Orce Nikolov 71"},
		{"City", "Skopje"},
		{"Zip", "1000"},
		{"Country", "North Macedonia"},
		{"Telephone", "+389 2 125 495"},
		{"Email", "filmfest@mol.com.mk"},
		{"OriginalAmount", "150"},
		{"OriginalCurrency", "EUR"},
	}
	header, checksum := computeChecksum("TEST_PASS", entries)
	wantHeader := "18AmountToPay,PayToMerchant,MerchantName,AmountCurrency,Details1,Details2,PaymentOKURL,PaymentFailURL,FirstName,LastName,Address,City,Zip,Country,Telephone,Email,OriginalAmount,OriginalCurrency,004010012003012009024026005008015006004015014019003003"
	wantChecksum := "1BD05EFFE58D83DF803E679C082B10C6D7CE6DBE3E28589DE7131F7BD772CBFE"
	if header != wantHeader {
		t.Fatalf("header mismatch\nwant %s\n got %s", wantHeader, header)
	}
	if strings.ToUpper(checksum) != wantChecksum {
		t.Fatalf("checksum mismatch: want %s got %s", wantChecksum, checksum)
	}
}

func TestBuildChecksumMatchesV35SpecExample(t *testing.T) {
	entries := []entry{
		{"AmountToPay", "1300"},
		{"PayToMerchant", "1000000047"},
		{"MerchantName", "MKPAYMK1"},
		{"AmountCurrency", "MKD"},
		{"Details1", "Invoice1000"},
		{"Details2", "123456789"},
		{"PaymentOKURL", "http://merchantOKurl.com"},
		{"PaymentFailURL", "http://merchantFailurl.com"},
		{"FirstName", "Dejan"},
		{"LastName", "Pavlovic"},
		{"Address", "Orce Nikolov 71"},
		{"City", "Skopje"},
		{"Zip", "1000"},
		{"Country", "807"},
		{"Telephone", "+389 2 125 495"},
		{"Email", "filmfest@mol.com.mk"},
		{"OriginalAmount", "150"},
		{"OriginalCurrency", "EUR"},
	}
	header, checksum := computeChecksum("TEST_PASS", entries)
	wantHeader := "18AmountToPay,PayToMerchant,MerchantName,AmountCurrency,Details1,Details2,PaymentOKURL,PaymentFailURL,FirstName,LastName,Address,City,Zip,Country,Telephone,Email,OriginalAmount,OriginalCurrency,004010008003011009024026005008015006004003014019003003"
	wantChecksum := "28C4AAC8417A9D8289E1A5F9D64E57D310C8498CBB9ECFA3C1F2CCA6EDEE6A22"
	if header != wantHeader {
		t.Fatalf("header mismatch\nwant %s\n got %s", wantHeader, header)
	}
	if strings.ToUpper(checksum) != wantChecksum {
		t.Fatalf("checksum mismatch: want %s got %s", wantChecksum, checksum)
	}
}

func testSettings(mode Mode) Settings {
	return Settings{Provider: "cpay", Mode: mode, MerchantID: "1000002800", MerchantName: "HILI DEV DOO"}
}

func testCheckout() Checkout {
	co := Checkout{Reference: "A1B2C3", AmountMinor: 120000, Currency: "MKD", Lang: "mk",
		OKURL: "https://shop.example/shop/pay/ok", FailURL: "https://shop.example/shop/pay/fail"}
	co.Buyer.FirstName = "Ана"
	co.Buyer.LastName = "Петровска"
	co.Buyer.Email = "ana@example.com"
	co.Buyer.Phone = "070 123 456"
	return co
}

func mockReturn(t *testing.T, s Settings, sec Secret, approve bool) url.Values {
	t.Helper()
	form, err := CPay{}.BuildCheckout(s, sec, testCheckout())
	if err != nil {
		t.Fatal(err)
	}
	v, err := CPay{}.MockReturn(s, sec, form, approve)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCPayVerify_RejectsTamperedAmount(t *testing.T) {
	s := testSettings(ModeMock)
	v := mockReturn(t, s, nil, true)
	v.Set("AmountToPay", "130000")
	_, err := CPay{}.VerifyCallback(s, nil, v, ChannelBrowser)
	if !errors.Is(err, ErrBadSignature) {
		t.Fatalf("want ErrBadSignature, got %v", err)
	}
	v.Set("AmountToPay", "1300")
	if _, err := (CPay{}).VerifyCallback(s, nil, v, ChannelBrowser); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("length change: want ErrBadSignature, got %v", err)
	}
}

func TestCPayVerify_BrowserFailureInProdIsUnresolved(t *testing.T) {
	// prod forms cannot be mocked, so sign a return with the mock helpers
	// under a prod-mode settings copy.
	mock := testSettings(ModeMock)
	sec := Secret{"checksum_key": "real-key"}
	v := mockReturn(t, mock, sec, false)
	prod := testSettings(ModeProd)
	r, err := CPay{}.VerifyCallback(prod, sec, v, ChannelBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusUnresolved {
		t.Fatalf("browser: got %q", r.Status)
	}
	r, err = CPay{}.VerifyCallback(prod, sec, v, ChannelPush)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusFailed {
		t.Fatalf("push: got %q", r.Status)
	}
}

func TestCPayMockRoundTrip(t *testing.T) {
	s := testSettings(ModeMock)
	form, err := CPay{}.BuildCheckout(s, nil, testCheckout())
	if err != nil {
		t.Fatal(err)
	}
	if form.URL != MockURL {
		t.Fatalf("url = %q", form.URL)
	}
	if ref, err := (CPay{}).FormReference(form.Fields); err != nil || ref != "A1B2C3" {
		t.Fatalf("FormReference = %q, %v", ref, err)
	}
	if _, err := (CPay{}).FormReference(map[string]string{}); err == nil {
		t.Fatal("empty form must have no reference")
	}
	v, err := CPay{}.MockReturn(s, nil, form, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := CPay{}.VerifyCallback(s, nil, v, ChannelBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusSuccess || r.AmountMinor != 120000 || r.Currency != "MKD" || r.Reference != "A1B2C3" || r.BankRef != "MOCKA1B2C3" {
		t.Fatalf("result = %+v", r)
	}
	v, _ = CPay{}.MockReturn(s, nil, form, false)
	r, err = CPay{}.VerifyCallback(s, nil, v, ChannelBrowser)
	if err != nil || r.Status != StatusFailed {
		t.Fatalf("declined: %+v %v", r, err)
	}
}

func TestCPayCurrencies(t *testing.T) {
	got := CPay{}.Currencies()
	if len(got) != 1 || got[0] != "MKD" {
		t.Fatalf("Currencies = %v", got)
	}
}

func TestCPayBuildCheckout_Guards(t *testing.T) {
	sec := Secret{"checksum_key": "k"}
	co := testCheckout()
	co.Currency = "EUR"
	if _, err := (CPay{}).BuildCheckout(testSettings(ModeTest), sec, co); err == nil {
		t.Fatal("EUR must be refused")
	}
	if _, err := (CPay{}).BuildCheckout(testSettings(ModeTest), nil, testCheckout()); err == nil {
		t.Fatal("missing key must be refused")
	}
	form, err := CPay{}.BuildCheckout(testSettings(ModeTest), sec, testCheckout())
	if err != nil {
		t.Fatal(err)
	}
	if form.URL != "https://vpos.cpay.com.mk/mk-MK" || form.Fields["isSimple"] != "true" || strings.Contains(form.Fields["CheckSumHeader"], "isSimple") {
		t.Fatalf("form = %+v", form)
	}
	if form.Fields["FirstName"] != "Ana" || form.Fields["Telephone"] != "38970123456" {
		t.Fatalf("sanitizing: %+v", form.Fields)
	}
}

// signedReturn signs a return with the given fields, covering exactly the
// named fields in header order.
func signedReturn(key string, fields map[string]string, names []string) url.Values {
	entries := make([]entry, 0, len(names))
	for _, n := range names {
		entries = append(entries, entry{n, fields[n]})
	}
	header, sum := computeChecksum(key, entries)
	v := url.Values{}
	for k, val := range fields {
		v.Set(k, val)
	}
	v.Set("ReturnCheckSumHeader", header)
	v.Set("ReturnCheckSum", sum)
	return v
}

var allReturnFields = []string{"AmountToPay", "PayToMerchant", "MerchantName", "AmountCurrency", "Details2", "PaymentOKURL", "PaymentFailURL", "cPayPaymentRef"}

func baseReturnFields() map[string]string {
	return map[string]string{
		"AmountToPay": "120000", "PayToMerchant": "1000002800", "MerchantName": "HILI DEV DOO",
		"AmountCurrency": "MKD", "Details2": "A1B2C3", "cPayPaymentRef": "123456",
		"PaymentOKURL": "https://shop.example/ok", "PaymentFailURL": "https://shop.example/fail",
	}
}

func TestCPayVerify_RejectsHeaderMissingRequiredField(t *testing.T) {
	s := testSettings(ModeTest)
	sec := Secret{"checksum_key": "k"}
	for _, omit := range []string{"Details2", "AmountToPay", "AmountCurrency", "PayToMerchant", "PaymentOKURL", "PaymentFailURL"} {
		t.Run(omit, func(t *testing.T) {
			var names []string
			for _, n := range allReturnFields {
				if n != omit {
					names = append(names, n)
				}
			}
			v := signedReturn("k", baseReturnFields(), names)
			if _, err := (CPay{}).VerifyCallback(s, sec, v, ChannelPush); !errors.Is(err, ErrBadSignature) {
				t.Fatalf("want ErrBadSignature, got %v", err)
			}
		})
	}
	// sanity: the full header verifies
	v := signedReturn("k", baseReturnFields(), allReturnFields)
	if r, err := (CPay{}).VerifyCallback(s, sec, v, ChannelPush); err != nil || r.Status != StatusSuccess {
		t.Fatalf("full header: %+v %v", r, err)
	}
}

func TestCPayVerify_RejectsMerchantAndCurrencyMismatch(t *testing.T) {
	sec := Secret{"checksum_key": "k"}
	t.Run("merchant", func(t *testing.T) {
		s := testSettings(ModeTest)
		s.MerchantID = "999"
		v := signedReturn("k", baseReturnFields(), allReturnFields)
		if _, err := (CPay{}).VerifyCallback(s, sec, v, ChannelPush); err == nil || errors.Is(err, ErrBadSignature) {
			t.Fatalf("want mismatch error, got %v", err)
		}
	})
	t.Run("currency", func(t *testing.T) {
		f := baseReturnFields()
		f["AmountCurrency"] = "EUR"
		v := signedReturn("k", f, allReturnFields)
		if _, err := (CPay{}).VerifyCallback(testSettings(ModeTest), sec, v, ChannelPush); err == nil || errors.Is(err, ErrBadSignature) {
			t.Fatalf("want mismatch error, got %v", err)
		}
	})
}

func TestCPayVerify_ModeRules(t *testing.T) {
	sec := Secret{"checksum_key": "real-key"}
	v := signedReturn("real-key", baseReturnFields(), allReturnFields)
	for _, mode := range []Mode{"", "staging"} {
		if _, err := (CPay{}).VerifyCallback(testSettings(mode), sec, v, ChannelBrowser); err == nil {
			t.Fatalf("mode %q must be rejected", mode)
		}
	}
	prod := testSettings(ModeProd)
	r, err := CPay{}.VerifyCallback(prod, sec, v, ChannelBrowser)
	if err != nil || r.Status != StatusUnresolved {
		t.Fatalf("prod browser success: %+v %v", r, err)
	}
	r, err = CPay{}.VerifyCallback(prod, sec, v, ChannelPush)
	if err != nil || r.Status != StatusSuccess {
		t.Fatalf("prod push success: %+v %v", r, err)
	}
}
