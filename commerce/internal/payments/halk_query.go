package payments

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"
)

// halkSandboxAPIURL is the Asseco sandbox XML API, used in test mode.
const halkSandboxAPIURL = "https://torus-stage-halkbankmacedonia.asseco-see.com.tr/fim/api"

// halkProdAPIURL is Halkbank Macedonia's production XML API.
const halkProdAPIURL = "https://epay.halkbank.mk/fim/api"

// ErrNotConfigured means the provider cannot query a payment's status: it
// has no API credentials (or, in production, no API URL).
var ErrNotConfigured = errors.New("payments: status query is not configured")

// StatusQuerier is a provider that can ask the bank for the state of a
// payment. It never starts or reverses a financial operation.
type StatusQuerier interface {
	QueryStatus(ctx context.Context, s Settings, sec Secret, issued Checkout) (Result, error)
}

// MockQueryResult is the mock bank's answer for an attempt whose mock page
// recorded outcome ("approved", "declined" or "" for no choice yet).
func MockQueryResult(issued Checkout, outcome string) Result {
	r := Result{Reference: issued.Reference, AmountMinor: issued.AmountMinor, Currency: issued.Currency, Status: StatusFailed}
	if outcome == "approved" {
		r.Status, r.BankRef = StatusSuccess, "MOCK"+issued.Reference
	}
	return r
}

// HalkQueryConfigured reports whether QueryStatus can run with s and sec:
// mock mode always can; otherwise both API credentials are needed.
func HalkQueryConfigured(s Settings, sec Secret) bool {
	if s.Mode == ModeMock {
		return true
	}
	if sec["api_username"] == "" || sec["api_password"] == "" {
		return false
	}
	return true
}

func halkAPIURL(s Settings) string {
	if s.APIURL != "" {
		return s.APIURL
	}
	if s.Mode == ModeProd {
		return halkProdAPIURL
	}
	return halkSandboxAPIURL
}

func publicHalkIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, raw := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32"} {
		if netip.MustParsePrefix(raw).Contains(ip) {
			return false
		}
	}
	return true
}

func publicHalkHostname(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return publicHalkIP(ip)
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return strings.Contains(host, ".") && !strings.HasSuffix(host, ".localhost") && !strings.HasSuffix(host, ".local") && !strings.HasSuffix(host, ".internal")
}

// validHalkAPIURL accepts only https://<public host>/fim/api on port 443,
// without credentials, query or fragment.
func validHalkAPIURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.RawQuery == "" && u.Fragment == "" &&
		strings.EqualFold(u.Path, "/fim/api") && (u.Port() == "" || u.Port() == "443") && publicHalkHostname(u.Hostname())
}

// halkHTTPClient resolves at connection time and refuses every private or
// reserved address; it follows no redirect, so the API credentials reach
// only the configured endpoint.
var halkHTTPClient = func() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, errors.New("payments: invalid halk api address")
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("payments: halk api unavailable")
		}
		for _, ip := range ips {
			if !publicHalkIP(ip) {
				return nil, errors.New("payments: invalid halk api address")
			}
		}
		d := net.Dialer{Timeout: 10 * time.Second}
		return d.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
	return &http.Client{Transport: tr, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("payments: halk api redirect refused") }}
}()

// QueryStatus asks Halkbank's XML API (ORDERSTATUS by oid) for the state of
// the issued payment. Mock mode is answered by the store (MockQueryResult),
// never here.
func (h Halk) QueryStatus(ctx context.Context, s Settings, sec Secret, issued Checkout) (Result, error) {
	if s.Mode == ModeMock {
		return Result{}, errors.New("payments: mock status is answered by the store")
	}
	if err := h.ValidateSettings(s); err != nil {
		return Result{}, err
	}
	if !HalkQueryConfigured(s, sec) {
		return Result{}, ErrNotConfigured
	}
	endpoint := halkAPIURL(s)
	if !validHalkAPIURL(endpoint) {
		return Result{}, errors.New("payments: invalid halk api url")
	}
	if _, ok := halkNumeric[issued.Currency]; !ok || !validReference(issued.Reference) || issued.AmountMinor <= 0 {
		return Result{}, errors.New("payments: invalid halk query")
	}
	req := struct {
		XMLName  xml.Name `xml:"CC5Request"`
		Name     string   `xml:"Name"`
		Password string   `xml:"Password"`
		ClientID string   `xml:"ClientId"`
		OrderID  string   `xml:"OrderId"`
		Query    string   `xml:"Extra>ORDERSTATUS"`
	}{Name: sec["api_username"], Password: sec["api_password"], ClientID: s.MerchantID, OrderID: issued.Reference, Query: "QUERY"}
	data, err := xml.Marshal(req)
	if err != nil {
		return Result{}, errors.New("payments: invalid halk query")
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(url.Values{"DATA": {string(data)}}.Encode()))
	if err != nil {
		return Result{}, errors.New("payments: invalid halk api url")
	}
	hr.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := halkHTTPClient.Do(hr)
	if err != nil {
		return Result{}, errors.New("payments: halk status query unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, errors.New("payments: halk status query unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024+1))
	if err != nil || len(raw) > 256*1024 {
		return Result{}, errors.New("payments: invalid halk status response")
	}
	return parseHalkOrderStatus(raw, s, issued)
}

// parseHalkOrderStatus maps an ORDERSTATUS answer as train-buddy does: a
// captured sale of the issued amount is a success, a declined sale a
// failure, anything else unresolved; a malformed or contradictory answer is
// an error.
func parseHalkOrderStatus(raw []byte, s Settings, issued Checkout) (Result, error) {
	var fields map[string]string
	fail := func() (Result, error) {
		return Result{}, &QueryError{ErrMsg: fields["ErrMsg"], ProcReturnCode: fields["ProcReturnCode"]}
	}
	dec := xml.NewDecoder(strings.NewReader(string(raw)))
	dec.CharsetReader = halkCharsetReader
	fields = map[string]string{}
	path := []string{}
	roots := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail()
		}
		switch tok := tok.(type) {
		case xml.Directive:
			return fail()
		case xml.StartElement:
			if len(path) == 0 {
				roots++
				if roots != 1 || tok.Name.Local != "CC5Response" {
					return fail()
				}
				path = append(path, tok.Name.Local)
				continue
			}
			if len(path) == 1 && tok.Name.Local == "Extra" {
				path = append(path, "Extra")
				continue
			}
			if len(path) > 2 {
				return fail()
			}
			var v string
			if dec.DecodeElement(&v, &tok) != nil {
				return fail()
			}
			if _, dup := fields[tok.Name.Local]; dup {
				return fail()
			}
			fields[tok.Name.Local] = strings.TrimSpace(v)
		case xml.EndElement:
			if len(path) > 0 {
				path = path[:len(path)-1]
			}
		}
	}
	if roots != 1 || len(path) != 0 {
		return fail()
	}
	if halkNoRecord(fields, issued.Reference) {
		return Result{Reference: issued.Reference, Status: StatusFailed, AmountMinor: issued.AmountMinor,
			Currency: issued.Currency, Raw: fields}, nil
	}
	if fields["Response"] != "Approved" || fields["ProcReturnCode"] != "00" {
		return fail()
	}
	if pairs := fields["ORDERSTATUS"]; pairs != "" {
		for _, pair := range halkOrderStatusPairs(pairs) {
			name, value, ok := strings.Cut(strings.TrimSpace(pair), ":")
			if !ok {
				return fail()
			}
			value = strings.TrimSpace(value)
			if old, exists := fields[name]; exists && old != value {
				return fail()
			}
			fields[name] = value
		}
	}
	if fields["OrderId"] != issued.Reference || fields["ORD_ID"] != issued.Reference {
		return fail()
	}
	if m := fields["ClientId"]; m != "" && m != s.MerchantID {
		return fail()
	}
	num := halkNumeric[issued.Currency]
	for _, k := range []string{"Currency", "CURRENCY"} {
		if c := fields[k]; c != "" && c != num && c != issued.Currency {
			return fail()
		}
	}
	if fields["TransId"] == "" || fields["TRANS_ID"] != fields["TransId"] {
		return fail()
	}
	res := Result{Reference: issued.Reference, Status: StatusUnresolved, AmountMinor: issued.AmountMinor,
		Currency: issued.Currency, BankRef: fields["TransId"], Raw: fields}
	amount := func(k string) bool {
		v := fields[k]
		if v == "" {
			return false
		}
		for _, r := range v {
			if r < '0' || r > '9' {
				return false
			}
		}
		n, err := strconv.ParseInt(v, 10, 64)
		return err == nil && n == issued.AmountMinor
	}
	if !amount("ORIG_TRANS_AMT") {
		return fail()
	}
	state, charge := fields["TRANS_STAT"], fields["CHARGE_TYPE_CD"]
	switch {
	case charge == "S" && (state == "C" || state == "S") && amount("CAPTURE_AMT"):
		if code := fields["PROC_RET_CD"]; code != "" && code != "00" {
			return fail()
		}
		res.Status = StatusSuccess
	case charge == "S" && state == "D":
		res.Status = StatusFailed
	}
	return res, nil
}

// QueryError is a status answer that could not be used. It carries the
// bank's ErrMsg and ProcReturnCode (never credentials) for the log.
type QueryError struct{ ErrMsg, ProcReturnCode string }

func (e *QueryError) Error() string {
	return fmt.Sprintf("payments: halk status unresolved (ProcReturnCode %q, ErrMsg %q)", e.ProcReturnCode, e.ErrMsg)
}

// halkNoRecord reports whether a well-formed answer says the bank has no
// transaction for the reference at all (the buyer never paid): Response
// Error, no TransId, no transaction details, an ErrMsg saying "not found"
// or "no record", and an OrderId, if any, equal to the reference. The
// manual does not document this wording; anything else stays an error.
func halkNoRecord(f map[string]string, ref string) bool {
	if f["Response"] != "Error" || f["TransId"] != "" || f["TRANS_STAT"] != "" || f["ORDERSTATUS"] != "" ||
		f["TRANS_ID"] != "" || f["ORD_ID"] != "" {
		return false
	}
	if id, ok := f["OrderId"]; ok && id != "" && id != ref {
		return false
	}
	msg := strings.ToLower(f["ErrMsg"])
	for _, p := range []string{"no record", "record(s) not found", "record not found", "not found"} {
		if strings.Contains(msg, p) {
			return true
		}
	}
	return false
}

// halkCharsetReader decodes the API's ISO-8859-9 answers (encoding/xml
// refuses any declared encoding but UTF-8 without one).
func halkCharsetReader(label string, input io.Reader) (io.Reader, error) {
	if !strings.EqualFold(label, "iso-8859-9") {
		return nil, errors.New("payments: unsupported halk encoding")
	}
	return charmap.ISO8859_9.NewDecoder().Reader(input), nil
}

// halkOrderStatusPairs splits ORDERSTATUS into NAME:value pairs: by tab, or
// without a tab at each word of the form NAME: (a time value has a space).
func halkOrderStatusPairs(s string) []string {
	if strings.Contains(s, "\t") {
		return strings.Split(s, "\t")
	}
	var pairs []string
	for _, w := range strings.Fields(s) {
		if halkPairStart(w) || len(pairs) == 0 {
			pairs = append(pairs, w)
		} else {
			pairs[len(pairs)-1] += " " + w
		}
	}
	return pairs
}

func halkPairStart(w string) bool {
	name, _, ok := strings.Cut(w, ":")
	if !ok || name == "" || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	for _, r := range name {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}
