package payments

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func queryCheckout(ref string, amount int64) Checkout {
	return Checkout{Reference: ref, AmountMinor: amount, Currency: "MKD"}
}

// Ported from train-buddy's TestHALKQueryMapping.
func TestHalkQueryMapping(t *testing.T) {
	for _, style := range []string{"tags", "pairs"} {
		for _, state := range []string{"C", "S", "A", "D", "PN", "NW", "R", "V", "unknown"} {
			for _, charge := range []string{"S", "C"} {
				extra := "<ORD_ID>P100</ORD_ID><TRANS_ID>bank</TRANS_ID><TRANS_STAT>" + state + "</TRANS_STAT><CHARGE_TYPE_CD>" + charge + "</CHARGE_TYPE_CD><ORIG_TRANS_AMT>12345</ORIG_TRANS_AMT><CAPTURE_AMT>12345</CAPTURE_AMT>"
				if style == "pairs" {
					extra = "<ORDERSTATUS>ORD_ID:P100\tTRANS_ID:bank\tTRANS_STAT:" + state + "\tCHARGE_TYPE_CD:" + charge + "\tORIG_TRANS_AMT:12345\tCAPTURE_AMT:12345</ORDERSTATUS>"
				}
				raw := `<CC5Response><Response>Approved</Response><ProcReturnCode>00</ProcReturnCode><OrderId>P100</OrderId><TransId>bank</TransId><Extra>` + extra + `</Extra></CC5Response>`
				res, err := parseHalkOrderStatus([]byte(raw), halkSettings(ModeTest), queryCheckout("P100", 12345))
				sale := charge == "S" && (state == "C" || state == "S")
				switch {
				case sale:
					if err != nil || res.Status != StatusSuccess || res.BankRef != "bank" || res.AmountMinor != 12345 || res.Currency != "MKD" || res.Reference != "P100" {
						t.Fatalf("%s %s %s: %+v %v", style, state, charge, res, err)
					}
				case charge == "S" && state == "D":
					if err != nil || res.Status != StatusFailed {
						t.Fatalf("%s D: %+v %v", style, res, err)
					}
				default:
					if err == nil && res.Status != StatusUnresolved {
						t.Fatalf("%s %s %s: %+v", style, state, charge, res)
					}
				}
			}
		}
	}
}

func TestHalkQueryRejectsContradictions(t *testing.T) {
	raw := `<CC5Response><Response>Approved</Response><ProcReturnCode>00</ProcReturnCode><OrderId>P100</OrderId><TransId>bank</TransId><Extra><ORD_ID>P100</ORD_ID><TRANS_ID>bank</TRANS_ID><CHARGE_TYPE_CD>S</CHARGE_TYPE_CD><TRANS_STAT>C</TRANS_STAT><ORIG_TRANS_AMT>12345</ORIG_TRANS_AMT><CAPTURE_AMT>12345</CAPTURE_AMT></Extra></CC5Response>`
	if res, err := parseHalkOrderStatus([]byte(raw), halkSettings(ModeTest), queryCheckout("P100", 12345)); err != nil || res.Status != StatusSuccess {
		t.Fatalf("base: %+v %v", res, err)
	}
	for _, bad := range []string{
		strings.Replace(raw, "<Extra>", "</CC5Response><CC5Response><Extra>", 1),
		strings.Replace(raw, "<CAPTURE_AMT>12345", "<CAPTURE_AMT>12346", 1),
		strings.Replace(raw, "<ORD_ID>P100", "<ORD_ID>other", 1),
		strings.Replace(raw, "</Extra>", "<Currency>978</Currency></Extra>", 1),
		strings.Replace(raw, "</Extra>", "<ORDERSTATUS>TRANS_STAT:V</ORDERSTATUS></Extra>", 1),
		strings.Replace(raw, "</Extra>", "<TRANS_STAT>C</TRANS_STAT></Extra>", 1),
		strings.Replace(raw, "<TRANS_ID>bank", "<TRANS_ID>other", 1),
		strings.Replace(raw, "<ORIG_TRANS_AMT>12345", "<ORIG_TRANS_AMT>1", 1),
		strings.Replace(raw, "</Extra>", "<ClientId>other</ClientId></Extra>", 1),
	} {
		if res, err := parseHalkOrderStatus([]byte(bad), halkSettings(ModeTest), queryCheckout("P100", 12345)); err == nil && res.Status == StatusSuccess {
			t.Fatalf("accepted contradictory query %s", bad)
		}
	}
	// A record the bank does not know is an error, not a decline.
	missing := `<CC5Response><Response>Error</Response><ProcReturnCode>99</ProcReturnCode><OrderId>P100</OrderId></CC5Response>`
	if _, err := parseHalkOrderStatus([]byte(missing), halkSettings(ModeTest), queryCheckout("P100", 12345)); err == nil {
		t.Fatal("accepted an error answer")
	}
}

// Ported: the production API answers in ISO-8859-9 and separates the pairs
// of ORDERSTATUS with tabs or spaces.
func TestHalkQueryProductionAnswer(t *testing.T) {
	answer := func(separator, message string) []byte {
		pairs := strings.Join([]string{"ORD_ID:P56", "CHARGE_TYPE_CD:S", "ORIG_TRANS_AMT:120000", "CAPTURE_AMT:120000", "TRANS_STAT:C", "AUTH_DTTM:2026-11-19 17:29:25.587", "CAPTURE_DTTM:2026-11-19 17:29:25.587", "AUTH_CODE:ARW3JQ"}, separator)
		return []byte(`<?xml version="1.0" encoding="ISO-8859-9"?><CC5Response>
  <OrderId>P56</OrderId>
  <Response>Approved</Response>
  <HostRefNum/>
  <ProcReturnCode>00</ProcReturnCode>
  <TransId>26323QdXGAfolhl8563</TransId>
  <ErrMsg>` + message + `</ErrMsg>
  <Extra>
    <AUTH_CODE>ARW3JQ</AUTH_CODE>
    <HOST_REF_NUM>632316668295</HOST_REF_NUM>
    <AUTH_DTTM>2026-11-19 17:29:25.587</AUTH_DTTM>
    <MDSTATUS>1</MDSTATUS>
    <ORD_ID>P56</ORD_ID>
    <TRANS_ID>26323QdXGAfolhl8563</TRANS_ID>
    <CHARGE_TYPE_CD>S</CHARGE_TYPE_CD>
    <TRANS_STAT>C</TRANS_STAT>
    <CAPTURE_DTTM>2026-11-19 17:29:25.587</CAPTURE_DTTM>
    <ORIG_TRANS_AMT>120000</ORIG_TRANS_AMT>
    <CAPTURE_AMT>120000</CAPTURE_AMT>
    <PROC_RET_CD>00</PROC_RET_CD>
    <ORDERSTATUS>` + pairs + `</ORDERSTATUS>
    <NUMCODE>00</NUMCODE>
  </Extra>
</CC5Response>`)
	}
	co := queryCheckout("P56", 120000)
	for name, raw := range map[string][]byte{
		"tabs":         answer("\t", "&#1047;&#1072;&#1087;&#1080;&#1089; P56"),
		"spaces":       answer(" ", "&#1047;&#1072;&#1087;&#1080;&#1089; P56"),
		"turkish byte": answer(" ", "Kay\xfdt bulundu"),
	} {
		res, err := parseHalkOrderStatus(raw, halkSettings(ModeProd), co)
		if err != nil || res.Status != StatusSuccess || res.BankRef != "26323QdXGAfolhl8563" || res.AmountMinor != 120000 {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
	}
	contradiction := strings.Replace(string(answer(" ", "x")), "CAPTURE_AMT:120000", "CAPTURE_AMT:100", 1)
	if _, err := parseHalkOrderStatus([]byte(contradiction), halkSettings(ModeProd), co); err == nil {
		t.Fatal("accepted a contradicting ORDERSTATUS pair")
	}
	other := strings.Replace(string(answer("\t", "x")), "ISO-8859-9", "KOI8-R", 1)
	if _, err := parseHalkOrderStatus([]byte(other), halkSettings(ModeProd), co); err == nil {
		t.Fatal("accepted an unknown encoding")
	}
	if got := halkOrderStatusPairs("ORD_ID:P56 AUTH_DTTM:2026-11-19 17:29:25.587 TRANS_STAT:C"); len(got) != 3 || got[1] != "AUTH_DTTM:2026-11-19 17:29:25.587" {
		t.Fatalf("pairs: %q", got)
	}
}

func TestHalkQueryEUR(t *testing.T) {
	raw := `<CC5Response><Response>Approved</Response><ProcReturnCode>00</ProcReturnCode><OrderId>P1</OrderId><TransId>b</TransId><Extra><ORD_ID>P1</ORD_ID><TRANS_ID>b</TRANS_ID><CHARGE_TYPE_CD>S</CHARGE_TYPE_CD><TRANS_STAT>C</TRANS_STAT><ORIG_TRANS_AMT>500</ORIG_TRANS_AMT><CAPTURE_AMT>500</CAPTURE_AMT><CURRENCY>978</CURRENCY></Extra></CC5Response>`
	co := Checkout{Reference: "P1", AmountMinor: 500, Currency: "EUR"}
	if res, err := parseHalkOrderStatus([]byte(raw), halkSettings(ModeTest), co); err != nil || res.Status != StatusSuccess || res.Currency != "EUR" {
		t.Fatalf("%+v %v", res, err)
	}
	co.Currency = "MKD"
	if _, err := parseHalkOrderStatus([]byte(raw), halkSettings(ModeTest), co); err == nil {
		t.Fatal("accepted another currency")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func withHalkClient(t *testing.T, f roundTrip) {
	old := halkHTTPClient
	halkHTTPClient = &http.Client{Transport: f}
	t.Cleanup(func() { halkHTTPClient = old })
}

// Ported: the request is a read-only ORDERSTATUS query to the configured
// endpoint and the answer is bounded.
func TestHalkQueryStatusRequest(t *testing.T) {
	calls := 0
	withHalkClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.String() != halkSandboxAPIURL {
			t.Fatalf("wrong endpoint %s", r.URL)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		data := r.PostForm.Get("DATA")
		for _, want := range []string{"<Name>u&lt;&amp;</Name>", "<Password>p&amp;</Password>", "<ClientId>merchant</ClientId>", "<OrderId>P100</OrderId>", "<ORDERSTATUS>QUERY</ORDERSTATUS>"} {
			if !strings.Contains(data, want) {
				t.Fatalf("missing XML field %s in %s", want, data)
			}
		}
		if strings.Contains(data, "<Type>") || strings.Contains(data, "<Total>") {
			t.Fatal("financial operation sent")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 256*1024+1))), Header: http.Header{}}, nil
	})
	sec := Secret{"store_key": "k", "api_username": "u<&", "api_password": "p&"}
	if _, err := (Halk{}).QueryStatus(context.Background(), halkSettings(ModeTest), sec, queryCheckout("P100", 12345)); err == nil || calls != 1 {
		t.Fatalf("oversized response %v calls %d", err, calls)
	}
}

func TestHalkQueryStatusNeedsCredentials(t *testing.T) {
	withHalkClient(t, func(*http.Request) (*http.Response, error) { t.Fatal("called"); return nil, nil })
	for _, tc := range []struct {
		set Settings
		sec Secret
	}{
		{halkSettings(ModeTest), Secret{"store_key": "k"}},
		{halkSettings(ModeTest), Secret{"store_key": "k", "api_username": "u"}},
	} {
		if _, err := (Halk{}).QueryStatus(context.Background(), tc.set, tc.sec, queryCheckout("P1", 1)); !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("%+v: %v", tc.set, err)
		}
	}
	if !HalkQueryConfigured(halkSettings(ModeMock), Secret{}) {
		t.Fatal("mock needs no api credentials")
	}
}

func TestHalkProdDefaults(t *testing.T) {
	s := halkSettings(ModeProd)
	if err := (Halk{}).ValidateSettings(s); err != nil {
		t.Fatalf("prod without url overrides: %v", err)
	}
	if halkURL(s) != "https://epay.halkbank.mk/fim/est3Dgate" || halkAPIURL(s) != "https://epay.halkbank.mk/fim/api" {
		t.Fatalf("prod defaults: %s %s", halkURL(s), halkAPIURL(s))
	}
	if !validHalkAPIURL(halkAPIURL(s)) {
		t.Fatal("prod api default rejected by validation")
	}
	if !HalkQueryConfigured(s, Secret{"api_username": "u", "api_password": "p"}) {
		t.Fatal("prod with credentials should be queryable")
	}
	s.CheckoutURL, s.APIURL = "https://bank.example.com/fim/est3Dgate", "https://bank.example.com/fim/api"
	if halkURL(s) != s.CheckoutURL || halkAPIURL(s) != s.APIURL {
		t.Fatal("overrides ignored")
	}
	if halkURL(halkSettings(ModeTest)) != halkSandboxURL || halkAPIURL(halkSettings(ModeTest)) != halkSandboxAPIURL {
		t.Fatal("test defaults")
	}
}

func TestHalkAPIURLValidation(t *testing.T) {
	for _, u := range []string{"http://bank.test/fim/api", "https://127.0.0.1/fim/api", "https://169.254.169.254/fim/api", "https://bank.local/fim/api", "https://bank.test:8443/fim/api", "https://user:pass@bank.test/fim/api", "https://bank.test/fim/api?redirect=x", "https://bank.test/other"} {
		s := halkSettings(ModeTest)
		s.APIURL = u
		if (Halk{}).ValidateSettings(s) == nil {
			t.Fatalf("accepted %s", u)
		}
	}
	s := halkSettings(ModeProd)
	s.CheckoutURL = "https://bank.example.com/fim/est3Dgate"
	s.APIURL = "https://bank.example.com/fim/api"
	if err := (Halk{}).ValidateSettings(s); err != nil {
		t.Fatal(err)
	}
}

func TestMockQueryResult(t *testing.T) {
	co := queryCheckout("P1", 700)
	if r := MockQueryResult(co, "approved"); r.Status != StatusSuccess || r.BankRef == "" || r.AmountMinor != 700 || r.Currency != "MKD" {
		t.Fatalf("%+v", r)
	}
	if r := MockQueryResult(co, "declined"); r.Status != StatusFailed {
		t.Fatalf("%+v", r)
	}
	// No choice on the mock page: the mock bank has no payment.
	if r := MockQueryResult(co, ""); r.Status != StatusFailed {
		t.Fatalf("%+v", r)
	}
}

func TestHalkQueryNoRecord(t *testing.T) {
	co := queryCheckout("P100", 12345)
	ans := func(order, trans, msg string) []byte {
		return []byte(`<CC5Response><OrderId>` + order + `</OrderId><Response>Error</Response><ProcReturnCode>99</ProcReturnCode><TransId>` + trans + `</TransId><ErrMsg>` + msg + `</ErrMsg></CC5Response>`)
	}
	for _, msg := range []string{"No record found for P100", "Record(s) not found", "RECORD NOT FOUND", "Order not found"} {
		if res, err := parseHalkOrderStatus(ans("P100", "", msg), halkSettings(ModeTest), co); err != nil || res.Status != StatusFailed {
			t.Fatalf("%s: %+v %v", msg, res, err)
		}
	}
	if res, err := parseHalkOrderStatus(ans("", "", "No record found"), halkSettings(ModeTest), co); err != nil || res.Status != StatusFailed {
		t.Fatalf("no OrderId: %+v %v", res, err)
	}
	for name, raw := range map[string][]byte{
		"other order": ans("P999", "", "No record found for P999"),
		"trans id":    ans("P100", "T1", "No record found for P100"),
		"other error": ans("P100", "", "Invalid credentials"),
		"details":     []byte(`<CC5Response><OrderId>P100</OrderId><Response>Error</Response><TransId></TransId><ErrMsg>No record found</ErrMsg><Extra><TRANS_STAT>C</TRANS_STAT></Extra></CC5Response>`),
	} {
		_, err := parseHalkOrderStatus(raw, halkSettings(ModeTest), co)
		if err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	_, err := parseHalkOrderStatus(ans("P100", "", "Invalid credentials"), halkSettings(ModeTest), co)
	var qe *QueryError
	if !errors.As(err, &qe) || qe.ErrMsg != "Invalid credentials" || qe.ProcReturnCode != "99" {
		t.Fatalf("query error details: %v", err)
	}
}
