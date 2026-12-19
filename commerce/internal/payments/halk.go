package payments

import (
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// halkSandboxURL is the Asseco sandbox endpoint, used in test mode.
	halkSandboxURL = "https://torus-stage-halkbankmacedonia.asseco-see.com.tr/fim/est3Dgate"
	// halkProdURL is Halkbank Macedonia's production 3D Pay Hosting gate.
	halkProdURL = "https://epay.halkbank.mk/fim/est3Dgate"
	// halkRefreshSeconds is how long the hosted page shows its result before
	// it posts to okUrl or failUrl (the bank waits ~30 s without the field and
	// most buyers close the page first).
	halkRefreshSeconds = "5"
	mockStoreKey       = "MOCK_KEY"
)

// halkNumeric maps the supported ISO alpha currencies to numeric codes.
var halkNumeric = map[string]string{"MKD": "807", "EUR": "978", "USD": "840"}

// Halk is the Halkbank (Asseco 3D Pay Hosting, hash ver3) provider.
type Halk struct{}

func (Halk) ID() string             { return "halk" }
func (Halk) SecretFields() []string { return []string{"store_key", "api_username", "api_password"} }
func (Halk) Currencies() []string   { return []string{"MKD", "EUR", "USD"} }

func (Halk) ValidateSettings(s Settings) error {
	if s.Provider != "halk" {
		return errors.New("payments: provider is not halk")
	}
	if !s.Mode.Valid() {
		return errors.New("payments: invalid mode")
	}
	if strings.TrimSpace(s.MerchantID) == "" || strings.TrimSpace(s.MerchantName) == "" {
		return errors.New("payments: merchant id and name are required")
	}
	if s.CheckoutURL != "" {
		u, err := url.Parse(s.CheckoutURL)
		if err != nil || u.Host == "" || u.Scheme != "https" || u.User != nil || u.Fragment != "" {
			return errors.New("payments: invalid checkout url")
		}
	}
	if s.APIURL != "" && !validHalkAPIURL(s.APIURL) {
		return errors.New("payments: invalid api url")
	}
	return nil
}

func halkKey(s Settings, sec Secret) (string, error) {
	key := sec["store_key"]
	if key == "" && s.Mode == ModeMock {
		return mockStoreKey, nil
	}
	if key == "" {
		return "", errors.New("payments: halk store key is not set")
	}
	return key, nil
}

func halkURL(s Settings) string {
	if s.Mode == ModeMock {
		return MockURL
	}
	if s.CheckoutURL != "" {
		return s.CheckoutURL
	}
	if s.Mode == ModeProd {
		return halkProdURL
	}
	return halkSandboxURL
}

// halkHashVer3 hashes the values sorted by lower-cased name, with "\" and "|"
// escaped, joined by "|" and followed by the store key; SHA-512, base64.
// "hash" and "encoding" are skipped. Case aliases, repeated names and a
// storeKey field are rejected rather than guessed.
func halkHashVer3(values url.Values, key string) (string, error) {
	names := make([]string, 0, len(values))
	seen := map[string]bool{}
	for name, vs := range values {
		lower := strings.ToLower(name)
		if seen[lower] || len(vs) != 1 || !utf8.ValidString(name) || !utf8.ValidString(vs[0]) || lower == "storekey" {
			return "", errors.New("payments: ambiguous halk parameters")
		}
		seen[lower] = true
		if lower != "hash" && lower != "encoding" {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	escape := strings.NewReplacer(`\`, `\\`, `|`, `\|`)
	var data strings.Builder
	for _, name := range names {
		data.WriteString(escape.Replace(values[name][0]))
		data.WriteByte('|')
	}
	data.WriteString(escape.Replace(key))
	sum := sha512.Sum512([]byte(data.String()))
	return base64.StdEncoding.EncodeToString(sum[:]), nil
}

func halkValue(f url.Values, name string) string {
	for k, vs := range f {
		if strings.EqualFold(k, name) && len(vs) == 1 {
			return vs[0]
		}
	}
	return ""
}

func (h Halk) BuildCheckout(s Settings, sec Secret, co Checkout) (Form, error) {
	if err := h.ValidateSettings(s); err != nil {
		return Form{}, err
	}
	key, err := halkKey(s, sec)
	if err != nil {
		return Form{}, err
	}
	num, ok := halkNumeric[co.Currency]
	if !ok {
		return Form{}, errors.New("payments: halk does not support currency " + co.Currency)
	}
	if co.AmountMinor <= 0 {
		return Form{}, errors.New("payments: halk needs a positive amount")
	}
	if !validReference(co.Reference) {
		return Form{}, errors.New("payments: halk reference must be 1-10 alphanumeric characters")
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return Form{}, err
	}
	fields := url.Values{
		"clientid":      {s.MerchantID},
		"storetype":     {"3d_pay_hosting"},
		"trantype":      {"Auth"},
		"amount":        {fmt.Sprintf("%d.%02d", co.AmountMinor/100, co.AmountMinor%100)},
		"currency":      {num},
		"oid":           {co.Reference},
		"okUrl":         {co.OKURL},
		"failUrl":       {co.FailURL},
		"lang":          {"en"},
		"encoding":      {"utf-8"},
		"rnd":           {hex.EncodeToString(nonce)},
		"hashAlgorithm": {"ver3"},
		"Instalment":    {""},
		"refreshtime":   {halkRefreshSeconds},
	}
	hash, err := halkHashVer3(fields, key)
	if err != nil {
		return Form{}, err
	}
	out := make(map[string]string, len(fields)+1)
	for k, vs := range fields {
		out[k] = vs[0]
	}
	out["hash"] = hash
	return Form{URL: halkURL(s), Fields: out}, nil
}

func (Halk) FormReference(fields map[string]string) (string, error) {
	ref := fields["oid"]
	if !validReference(ref) {
		return "", errors.New("payments: form has no valid reference")
	}
	return ref, nil
}

// MockReturn plays the bank: it checks the issued form's own hash and returns
// the signed return parameters for an approved or declined payment.
func (Halk) MockReturn(s Settings, sec Secret, f Form, approve bool) (url.Values, error) {
	if s.Mode != ModeMock {
		return nil, errors.New("payments: mock is unavailable")
	}
	key, err := halkKey(s, sec)
	if err != nil {
		return nil, err
	}
	in := url.Values{}
	for k, v := range f.Fields {
		in.Set(k, v)
	}
	want, err := halkHashVer3(in, key)
	if err != nil || subtle.ConstantTimeCompare([]byte(want), []byte(f.Fields["hash"])) != 1 {
		return nil, errors.New("payments: invalid mock form")
	}
	out := url.Values{}
	for k, v := range f.Fields {
		if k != "hash" {
			out.Set(k, v)
		}
	}
	out.Set("ReturnOid", f.Fields["oid"])
	if approve {
		out.Set("Response", "Approved")
		out.Set("ProcReturnCode", "00")
		out.Set("mdStatus", "1")
		out.Set("TransId", "MOCK"+f.Fields["oid"])
	} else {
		out.Set("Response", "Declined")
		out.Set("ProcReturnCode", "05")
		out.Set("mdStatus", "1")
	}
	hash, err := halkHashVer3(out, key)
	if err != nil {
		return nil, err
	}
	out.Set("HASH", hash)
	return out, nil
}

// VerifyCallback checks the return hash and the financial fields. Halk has no
// server push: the hash-verified browser return is final, success or failure,
// in every mode, so the channel is ignored.
func (h Halk) VerifyCallback(s Settings, sec Secret, v url.Values, _ Channel) (Result, error) {
	if err := h.ValidateSettings(s); err != nil {
		return Result{}, err
	}
	key, err := halkKey(s, sec)
	if err != nil {
		return Result{}, err
	}
	size := 0
	for k, vals := range v {
		if len(vals) != 1 {
			return Result{}, fmt.Errorf("payments: duplicate callback field %s", k)
		}
		size += len(k) + len(vals[0])
	}
	if size > callbackMaxLen {
		return Result{}, errors.New("payments: callback too large")
	}
	hash, err := halkHashVer3(v, key)
	if err != nil {
		return Result{}, err
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(halkValue(v, "hash"))) != 1 {
		return Result{}, ErrBadSignature
	}
	if enc := halkValue(v, "encoding"); enc != "" && !strings.EqualFold(enc, "utf-8") {
		return Result{}, errors.New("payments: unsupported encoding")
	}
	ref := halkValue(v, "oid")
	if !validReference(ref) {
		return Result{}, errors.New("payments: invalid reference")
	}
	if other := halkValue(v, "ReturnOid"); other != "" && other != ref {
		return Result{}, errors.New("payments: reference mismatch")
	}
	if halkValue(v, "clientid") != s.MerchantID ||
		!strings.EqualFold(halkValue(v, "trantype"), "Auth") ||
		!strings.EqualFold(halkValue(v, "storetype"), "3d_pay_hosting") {
		return Result{}, errors.New("payments: callback merchant or type mismatch")
	}
	cur := ""
	for alpha, num := range halkNumeric {
		if halkValue(v, "currency") == num {
			cur = alpha
		}
	}
	if cur == "" {
		return Result{}, errors.New("payments: callback currency mismatch")
	}
	amount, err := halkDecimalMinor(halkValue(v, "amount"))
	if err != nil || amount <= 0 {
		return Result{}, errors.New("payments: invalid amount")
	}
	res := Result{Reference: ref, Status: StatusUnresolved, AmountMinor: amount, Currency: cur,
		BankRef: halkValue(v, "TransId"), Raw: make(map[string]string, len(v))}
	for k, vals := range v {
		res.Raw[k] = vals[0]
	}
	response, code, md := halkValue(v, "Response"), halkValue(v, "ProcReturnCode"), halkValue(v, "mdStatus")
	switch {
	case response == "Approved" && code == "00" && (md == "1" || md == "2" || md == "3" || md == "4") && res.BankRef != "":
		res.Status = StatusSuccess
	case (response == "Declined" || response == "Error") && code != "" && code != "00":
		res.Status = StatusFailed
	}
	return res, nil
}

// halkDecimalMinor parses "123.45" into minor units.
func halkDecimalMinor(s string) (int64, error) {
	parts := strings.Split(s, ".")
	if len(parts) > 2 || len(parts[0]) == 0 {
		return 0, errors.New("invalid amount")
	}
	fraction := "00"
	if len(parts) == 2 {
		if len(parts[1]) < 1 || len(parts[1]) > 2 {
			return 0, errors.New("invalid amount")
		}
		fraction = (parts[1] + "0")[:2]
	}
	digits := parts[0] + fraction
	if len(digits) > 18 {
		return 0, errors.New("invalid amount")
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, errors.New("invalid amount")
		}
	}
	return strconv.ParseInt(digits, 10, 64)
}
