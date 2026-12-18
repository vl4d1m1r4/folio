package payments

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mozillazg/go-unidecode"
)

const (
	// cPayDefaultURL is the bank endpoint for test and prod; the path selects
	// the page language.
	cPayDefaultURL = "https://vpos.cpay.com.mk/"
	// mockChecksumKey signs the mock gateway when no key is configured.
	mockChecksumKey = "MOCK_KEY"
	callbackMaxLen  = 64 * 1024
)

// CPay is the cPay (CaSys) provider, protocol v3.5.
type CPay struct{}

func (CPay) ID() string             { return "cpay" }
func (CPay) SecretFields() []string { return []string{"checksum_key"} }
func (CPay) Currencies() []string   { return []string{"MKD"} }

func (CPay) ValidateSettings(s Settings) error {
	if s.Provider != "cpay" {
		return errors.New("payments: provider is not cpay")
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
	return nil
}

func cPayKey(s Settings, sec Secret) (string, error) {
	key := sec["checksum_key"]
	if key == "" && s.Mode == ModeMock {
		return mockChecksumKey, nil
	}
	if key == "" {
		return "", errors.New("payments: cpay checksum key is not set")
	}
	return key, nil
}

func cPayURL(s Settings, lang string) string {
	if s.Mode == ModeMock {
		return MockURL
	}
	if s.CheckoutURL != "" {
		return s.CheckoutURL
	}
	loc := "mk-MK"
	switch lang {
	case "en":
		loc = "en-US"
	case "sq":
		loc = "sq-AL"
	}
	return cPayDefaultURL + loc
}

// canonicalOrder is the fixed field order of the CheckSumHeader; only
// non-empty fields take part.
var canonicalOrder = []string{
	"AmountToPay", "PayToMerchant", "MerchantName", "AmountCurrency",
	"Details1", "Details2", "PaymentOKURL", "PaymentFailURL",
	"Fee", "CRef", "TransactionType", "Installment", "RPRef",
	"FirstName", "LastName", "Address", "City", "Zip", "Country",
	"Telephone", "Email", "OriginalAmount", "OriginalCurrency",
}

type entry struct{ Name, Value string }

func orderedEntries(params map[string]string) []entry {
	var out []entry
	for _, n := range canonicalOrder {
		if v := params[n]; v != "" {
			out = append(out, entry{n, v})
		}
	}
	return out
}

// computeChecksum builds the header "{NN}{Name1},...,{LLL1}..." (NN is the
// 2-digit count, LLL the 3-digit character length of each value) and the
// HMAC-SHA256 of header + values keyed with the checksum key.
func computeChecksum(key string, entries []entry) (header, checksum string) {
	var hb strings.Builder
	fmt.Fprintf(&hb, "%02d", len(entries))
	for _, e := range entries {
		hb.WriteString(e.Name)
		hb.WriteString(",")
	}
	for _, e := range entries {
		fmt.Fprintf(&hb, "%03d", utf8.RuneCountInString(e.Value))
	}
	header = hb.String()
	return header, checksumFor(key, header, entries)
}

func checksumFor(key, header string, entries []entry) string {
	var msg strings.Builder
	msg.WriteString(header)
	for _, e := range entries {
		msg.WriteString(e.Value)
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(msg.String()))
	return hex.EncodeToString(mac.Sum(nil))
}

func parseHeader(header string) (names []string, lengths []int) {
	if len(header) < 2 {
		return nil, nil
	}
	count, ok := fixedDigits(header[:2])
	if !ok || count == 0 {
		return nil, nil
	}
	rest := header[2:]
	for i := 0; i < count; i++ {
		idx := strings.Index(rest, ",")
		if idx < 0 {
			return nil, nil
		}
		names = append(names, rest[:idx])
		rest = rest[idx+1:]
	}
	for i := 0; i < count; i++ {
		if len(rest) < 3 {
			return nil, nil
		}
		l, ok := fixedDigits(rest[:3])
		if !ok {
			return nil, nil
		}
		lengths = append(lengths, l)
		rest = rest[3:]
	}
	if rest != "" {
		return nil, nil
	}
	return names, lengths
}

func fixedDigits(v string) (int, bool) {
	if v == "" {
		return 0, false
	}
	for _, r := range v {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

// validateSigned checks that header covers every required field, that the
// lengths match the values, and that the checksum is the HMAC of the whole.
func validateSigned(key string, f map[string]string, header, checksum string, required ...string) bool {
	names, lengths := parseHeader(header)
	if len(names) == 0 {
		return false
	}
	covered := make(map[string]bool, len(names))
	entries := make([]entry, 0, len(names))
	for i, n := range names {
		v, ok := f[n]
		if !ok || utf8.RuneCountInString(v) != lengths[i] {
			return false
		}
		covered[n] = true
		entries = append(entries, entry{n, v})
	}
	for _, r := range required {
		if !covered[r] {
			return false
		}
	}
	got, err := hex.DecodeString(checksum)
	if err != nil || len(got) == 0 {
		return false
	}
	want, _ := hex.DecodeString(checksumFor(key, header, entries))
	return hmac.Equal(got, want)
}

// returnHeader derives the return header: the first two names are swapped,
// and cPayPaymentRef is appended when there is a bank reference.
func returnChecksum(key string, f map[string]string, origHeader, bankRef string) (header, sum string) {
	names, _ := parseHeader(origHeader)
	if len(names) < 2 {
		return "", ""
	}
	names[0], names[1] = names[1], names[0]
	vals := make(map[string]string, len(f)+1)
	for k, v := range f {
		vals[k] = v
	}
	if bankRef != "" {
		vals["cPayPaymentRef"] = bankRef
		names = append(names, "cPayPaymentRef")
	}
	entries := make([]entry, 0, len(names))
	for _, n := range names {
		entries = append(entries, entry{n, vals[n]})
	}
	return computeChecksum(key, entries)
}

func validReference(ref string) bool {
	if ref == "" || len(ref) > 10 {
		return false
	}
	for _, r := range ref {
		if !asciiAlnum(r) {
			return false
		}
	}
	return true
}

func asciiAlnum(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func digitsOnly(v string) string {
	var b strings.Builder
	for _, r := range v {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func normalizeTelephone(phone string) string {
	d := strings.TrimPrefix(digitsOnly(phone), "00")
	if strings.HasPrefix(d, "0") {
		d = "389" + strings.TrimLeft(d, "0")
	} else if strings.HasPrefix(d, "7") && len(d) == 8 {
		d = "389" + d
	}
	return truncate(d, 15)
}

// sanitizeText transliterates to ASCII and keeps letters, digits and single
// spaces (and "@-/?=&" when special is set), as cPay accepts nothing else.
func sanitizeText(v string, max int, special bool) string {
	v = unidecode.Unidecode(v)
	var b strings.Builder
	prevSpace, prevAt := false, false
	for _, r := range v {
		ok := asciiAlnum(r) || r == ' ' || (special && strings.ContainsRune("@-/?=&", r))
		if !ok {
			continue
		}
		if r == '@' {
			if prevAt {
				continue
			}
			prevAt, prevSpace = true, false
			b.WriteRune(r)
			continue
		}
		prevAt = false
		if r == ' ' {
			if prevSpace {
				continue
			}
			prevSpace = true
		} else {
			prevSpace = false
		}
		b.WriteRune(r)
	}
	return truncate(strings.TrimSpace(b.String()), max)
}

func sanitizeEmail(v string) string {
	v = unidecode.Unidecode(v)
	var b strings.Builder
	prevAt := false
	for _, r := range strings.TrimSpace(v) {
		if r == '@' {
			if prevAt {
				continue
			}
			prevAt = true
			b.WriteRune(r)
			continue
		}
		if !asciiAlnum(r) && !strings.ContainsRune(".!#$%&'*+-/=?^_`{|}~", r) {
			continue
		}
		prevAt = false
		b.WriteRune(r)
	}
	return truncate(b.String(), 256)
}

func (c CPay) BuildCheckout(s Settings, sec Secret, co Checkout) (Form, error) {
	if err := c.ValidateSettings(s); err != nil {
		return Form{}, err
	}
	key, err := cPayKey(s, sec)
	if err != nil {
		return Form{}, err
	}
	if s.Mode == ModeProd && key == "TEST_PASS" {
		return Form{}, errors.New("payments: public test key cannot be used in production")
	}
	if co.Currency != "MKD" {
		return Form{}, errors.New("payments: cpay supports MKD only")
	}
	if co.AmountMinor <= 0 || co.AmountMinor%100 != 0 {
		return Form{}, errors.New("payments: cpay needs a positive whole-denar amount")
	}
	if !validReference(co.Reference) {
		return Form{}, errors.New("payments: cpay reference must be 1-10 alphanumeric characters")
	}
	params := map[string]string{
		"AmountToPay":    strconv.FormatInt(co.AmountMinor, 10), // minor units, per the cPay spec
		"PayToMerchant":  s.MerchantID,
		"MerchantName":   s.MerchantName,
		"AmountCurrency": "MKD",
		"Details1":       sanitizeText("Order "+co.Reference, 32, true),
		"Details2":       co.Reference,
		"PaymentOKURL":   co.OKURL,
		"PaymentFailURL": co.FailURL,
		"Telephone":      normalizeTelephone(co.Buyer.Phone),
		"Email":          sanitizeEmail(co.Buyer.Email),
	}
	if v := sanitizeText(co.Buyer.FirstName, 64, false); v != "" {
		params["FirstName"] = v
	}
	if v := sanitizeText(co.Buyer.LastName, 64, false); v != "" {
		params["LastName"] = v
	}
	header, sum := computeChecksum(key, orderedEntries(params))
	params["isSimple"] = "true" // sent, but not part of the checksum
	params["CheckSumHeader"] = header
	params["CheckSum"] = sum
	return Form{URL: cPayURL(s, co.Lang), Fields: params}, nil
}

func (CPay) FormReference(fields map[string]string) (string, error) {
	ref := fields["Details2"]
	if !validReference(ref) {
		return "", errors.New("payments: form has no valid reference")
	}
	return ref, nil
}

// MockReturn plays the bank: it checks the issued form's own checksum and
// returns the signed return parameters for an approved or declined payment.
func (CPay) MockReturn(s Settings, sec Secret, f Form, approve bool) (url.Values, error) {
	if s.Mode != ModeMock {
		return nil, errors.New("payments: mock is unavailable")
	}
	key, err := cPayKey(s, sec)
	if err != nil {
		return nil, err
	}
	fields := f.Fields
	if !validateSigned(key, fields, fields["CheckSumHeader"], fields["CheckSum"],
		"Details2", "AmountToPay", "AmountCurrency", "PayToMerchant", "PaymentOKURL", "PaymentFailURL") {
		return nil, errors.New("payments: invalid mock form")
	}
	bank := ""
	if approve {
		bank = "MOCK" + fields["Details2"]
	}
	header, sum := returnChecksum(key, fields, fields["CheckSumHeader"], bank)
	out := url.Values{}
	for k, v := range fields {
		out.Set(k, v)
	}
	if bank != "" {
		out.Set("cPayPaymentRef", bank)
	}
	out.Set("ReturnCheckSumHeader", header)
	out.Set("ReturnCheckSum", sum)
	return out, nil
}

// VerifyCallback checks the return signature and the financial fields. cPay
// signs nothing that tells a bank push from a browser return, so the caller
// supplies the channel: in prod only a push can settle a payment, a browser
// return is "unresolved" (read-only). A success needs a bank reference.
func (c CPay) VerifyCallback(s Settings, sec Secret, v url.Values, ch Channel) (Result, error) {
	if err := c.ValidateSettings(s); err != nil {
		return Result{}, err
	}
	key, err := cPayKey(s, sec)
	if err != nil {
		return Result{}, err
	}
	f := make(map[string]string, len(v))
	size := 0
	for k, vals := range v {
		if len(vals) != 1 {
			return Result{}, fmt.Errorf("payments: duplicate callback field %s", k)
		}
		size += len(k) + len(vals[0])
		f[k] = vals[0]
	}
	if size > callbackMaxLen {
		return Result{}, errors.New("payments: callback too large")
	}
	bank := f["cPayPaymentRef"]
	required := []string{"Details2", "AmountToPay", "AmountCurrency", "PayToMerchant", "PaymentOKURL", "PaymentFailURL"}
	if bank != "" {
		required = append(required, "cPayPaymentRef")
	}
	if !validateSigned(key, f, f["ReturnCheckSumHeader"], f["ReturnCheckSum"], required...) {
		return Result{}, ErrBadSignature
	}
	if !validReference(f["Details2"]) {
		return Result{}, errors.New("payments: invalid reference")
	}
	if f["AmountCurrency"] != "MKD" || f["PayToMerchant"] != s.MerchantID {
		return Result{}, errors.New("payments: callback currency or merchant mismatch")
	}
	amount, ok := fixedDigits(f["AmountToPay"])
	if !ok || amount <= 0 || len(f["AmountToPay"]) > 18 {
		return Result{}, errors.New("payments: invalid amount")
	}
	if s.Mode != ModeMock && bank != "" {
		if len(bank) > 10 || digitsOnly(bank) != bank {
			return Result{}, errors.New("payments: invalid bank reference")
		}
	}
	status := StatusFailed
	if bank != "" {
		status = StatusSuccess
	}
	if s.Mode == ModeProd && ch != ChannelPush {
		status = StatusUnresolved
	}
	return Result{
		Reference:   f["Details2"],
		Status:      status,
		AmountMinor: int64(amount),
		Currency:    "MKD",
		BankRef:     bank,
		Raw:         f,
	}, nil
}
